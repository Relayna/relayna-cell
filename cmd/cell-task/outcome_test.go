package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/sarattha/relayna-cell/internal/api"
	"github.com/sarattha/relayna-cell/internal/audit"
	"github.com/sarattha/relayna-cell/internal/engine"
	"github.com/sarattha/relayna-cell/internal/runtime"
	"github.com/sarattha/relayna-cell/pkg/cell"
	"github.com/sarattha/relayna-cell/pkg/client"
)

// Only the runtime is simulated. Admission, execution delivery, cleanup,
// inference evidence, launcher validation and the journal use production code.
type taskBackend struct {
	scenario string
	record   func(string, string, any) error
}

func (*taskBackend) Check(context.Context) error     { return nil }
func (*taskBackend) Reconcile(context.Context) error { return nil }
func (f *taskBackend) Prepare(_ context.Context, id string, _ cell.Spec) (runtime.Prepared, error) {
	if f.scenario == "prepare" {
		return runtime.Prepared{}, errors.New("registry credential must stay private")
	}
	return runtime.Prepared{ContainerID: id, IP: "192.0.2.1"}, nil
}
func (f *taskBackend) Start(context.Context, string) error {
	if f.scenario == "start" {
		return errors.New("private runtime error")
	}
	return nil
}
func (*taskBackend) Running(context.Context, string) (bool, error) { return true, nil }
func (*taskBackend) Kill(context.Context, string) error            { return nil }
func (f *taskBackend) Remove(context.Context, runtime.Prepared) error {
	if f.scenario == "cleanup" {
		return errors.New("cleanup failure")
	}
	return nil
}
func (*taskBackend) Wait(ctx context.Context, _ string) (int, error) {
	<-ctx.Done()
	return 0, ctx.Err()
}
func (*taskBackend) Logs(ctx context.Context, _ string, _, _ io.Writer) error {
	<-ctx.Done()
	return ctx.Err()
}
func (f *taskBackend) Exec(_ context.Context, id string, _ []string, _ io.Reader, out, _ io.Writer) (int, error) {
	switch f.scenario {
	case "output":
		_, err := io.WriteString(out, "invalid return")
		return 0, err
	case "denial":
		return 1, f.record(id, cell.TaskInferenceEventKind, cell.TaskInferenceDecision{Decision: "deny", Reason: "model_not_allowed"})
	default:
		_, err := io.WriteString(out, `{"result":"private result"}`)
		return 0, err
	}
}

func testTaskClient(t *testing.T, h http.Handler) *client.Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := &client.Client{HTTP: &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
		},
	}}}
	t.Cleanup(c.HTTP.CloseIdleConnections)
	return c
}

func TestTaskOutcomeJournal(t *testing.T) {
	for _, tc := range []struct{ scenario, stage string }{
		{"success", "completed"}, {"prepare", "prepare"}, {"start", "prepare"},
		{"denial", "execution"}, {"output", "output"}, {"cleanup", "cleanup"},
		{"inference_audit", "inference_audit"}, {"lost_reply", "completed"},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			store, err := audit.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { store.Close() })
			backend := &taskBackend{scenario: tc.scenario}
			m, err := engine.New(store, backend)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(m.Close)
			backend.record = m.Proxy.Log
			m.Proxy.TaskInference = func(http.ResponseWriter, *http.Request, string, cell.TaskInference) {}
			handler := api.Handler(m)
			var attempts atomic.Int32
			c := testTaskClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/task-outcome") && attempts.Add(1) == 1 && tc.scenario == "lost_reply" {
					handler.ServeHTTP(httptest.NewRecorder(), r)
					http.Error(w, "lost confirmation", 503)
					return
				}
				if tc.scenario == "inference_audit" && strings.HasSuffix(r.URL.Path, "/task-inference") {
					http.Error(w, "private server diagnostic", 503)
					return
				}
				handler.ServeHTTP(w, r)
			}))
			req := taskRequest{"task-123", "attempt-123", json.RawMessage(`{"secret":"private input"}`)}
			spec := taskDefaults("test:1", 10)
			if tc.scenario == "denial" || tc.scenario == "inference_audit" {
				spec.TaskInference = &cell.TaskInference{TaskID: req.TaskID, AttemptID: req.AttemptID}
			}
			got := executeTask(context.Background(), c, spec, req, "", nil)
			if !serverCellID.MatchString(got.CellID) || got.Stage != tc.stage || strings.Contains(got.Error, "private") {
				t.Fatalf("unexpected result: %+v", got)
			}
			success := tc.stage == "completed"
			if (got.Status == "completed") != success || (len(got.Result) != 0) != success {
				t.Fatalf("unexpected verdict: %+v", got)
			}
			if tc.scenario == "denial" && (got.Inference == nil || len(got.Inference.Events) != 1 || got.Inference.Events[0].Decision != "deny") {
				t.Fatalf("absent inference denial: %+v", got)
			}
			wantAttempts := int32(1)
			if tc.stage == "prepare" {
				wantAttempts = 0
			}
			if tc.scenario == "lost_reply" {
				wantAttempts = 2
			}
			if attempts.Load() != wantAttempts {
				t.Fatalf("got %d PUTs, want %d", attempts.Load(), wantAttempts)
			}
			events, err := store.Events(got.CellID, 0, 100)
			if err != nil {
				t.Fatal(err)
			}
			prep, terminal := 0, 0
			for _, event := range events {
				switch event.Kind {
				case "cell.prepare_failed":
					prep++
					data := event.Data.(map[string]any)
					if data["task"] != true || data["stage"] != "prepare" || data["reason"] != tc.scenario+"_failed" {
						t.Fatal(event)
					}
				case "task.finished":
					terminal++
					data := event.Data.(map[string]any)
					if event.Source != "control" || event.ExecutionID != got.ExecutionID || len(data) != 3 || data["name"] != taskName(req.TaskID, req.AttemptID) || data["status"] != got.Status || data["stage"] != tc.stage {
						t.Fatal(event)
					}
				default:
					continue
				}
				b, _ := json.Marshal(event)
				if bytes.Contains(b, []byte("private")) || bytes.Contains(b, []byte(req.TaskID)) || bytes.Contains(b, []byte(req.AttemptID)) {
					t.Fatalf("unsafe evidence: %s", b)
				}
			}
			if terminal != 1 || (prep == 1) != (tc.stage == "prepare") || events[len(events)-1].Kind != "task.finished" {
				t.Fatalf("wrong terminal events: %+v", events)
			}
		})
	}
}

func TestTaskCreationDiagnostic(t *testing.T) {
	req := taskRequest{"task", "attempt", json.RawMessage(`{}`)}
	run := func(c *client.Client) taskResponse {
		return executeTask(context.Background(), c, taskDefaults("test:1", 10), req, "", nil)
	}
	missing := client.New(filepath.Join(t.TempDir(), "missing.sock"))
	defer missing.HTTP.CloseIdleConnections()
	if got := run(missing); got.Status != "failed" || !strings.Contains(got.Error, "socket") {
		t.Fatal(got)
	}
	for _, body := range []string{`{"error":"private error","code":"private code","cell_id":"private"}`, "private error"} {
		got := run(testTaskClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "POST" {
				t.Error("failed task attempted cleanup")
			}
			http.Error(w, body, 422)
		})))
		if got.Status != "failed" || got.CellID != "" || strings.Contains(got.Error, "private") {
			t.Fatal(got)
		}
	}
}
