package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/sarattha/relayna-cell/internal/audit"
	"github.com/sarattha/relayna-cell/internal/engine"
	"github.com/sarattha/relayna-cell/internal/runtime"
	"github.com/sarattha/relayna-cell/pkg/cell"
)

func TestTaskOutcomeValidationAndReplay(t *testing.T) {
	dir := t.TempDir()
	reopen := func() *audit.Store {
		s, err := audit.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	store := reopen()
	const id = "recorded"
	const verdict = `{"stage":"completed","execution_id":"task-exec"}`
	for _, cid := range []string{id, "ordinary", "delivery", "cleanup", "wrong_exit", "missing_delete", "spoof"} {
		spec := cell.Spec{Name: "sdk-task:" + strings.Repeat("a", 64), Mode: "session", TaskOutcome: cid != "ordinary"}
		if err := store.Save(cell.Cell{ID: cid, Spec: spec, State: "deleted"}); err != nil {
			t.Fatal(err)
		}
		emit := func(execID, source, kind string, data any) {
			t.Helper()
			if err := store.Emit(cid, execID, source, kind, data); err != nil {
				t.Fatal(err)
			}
		}
		emit("task-exec", "control", "execution.requested", map[string]any{"command": []string{cell.TaskProgram}})
		source := "control"
		if cid == "spoof" {
			source = "workload"
		}
		exit := 0
		if cid == "wrong_exit" {
			exit = 1
		}
		emit("task-exec", source, "execution.finished", map[string]int{"exit_code": exit})
		emit("helper", "control", "execution.requested", map[string]any{"command": []string{"/cell-init", "read", "out"}})
		emit("helper", "control", "execution.finished", map[string]int{"exit_code": 0})
		if cid == "delivery" {
			emit("task-exec", "control", "execution.failed", nil)
		}
		if cid == "cleanup" {
			emit("", "control", "cell.cleanup_failed", nil)
		}
		if cid != "missing_delete" {
			emit("", "control", "cell.deleted", nil)
		}
	}
	start := func() (*engine.Manager, http.Handler) {
		m, err := engine.New(store, &streamingBackend{})
		if err != nil {
			t.Fatal(err)
		}
		return m, Handler(m)
	}
	manager, handler := start()
	put := func(cid, body string, want int) {
		t.Helper()
		req := httptest.NewRequest("PUT", "/v1alpha1/cells/"+cid+"/task-outcome", strings.NewReader(body))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != want {
			t.Errorf("got %d want %d for %s %s: %s", w.Code, want, cid, body, w.Body)
		}
	}
	for _, invalid := range []string{
		`{"stage":"completed"}`, `{"stage":"prepare"}`, `{"stage":"arbitrary"}`,
		`{"stage":"cleanup","status":"completed"}`, `{"stage":"cleanup"}{}`, strings.Repeat("x", 1100),
	} {
		put(id, invalid, 400)
	}
	for _, other := range []string{"ordinary", "delivery", "cleanup", "missing", "wrong_exit", "missing_delete", "spoof"} {
		put(other, verdict, 409)
	}
	for _, invalid := range []string{"helper", "other-exec"} {
		put(id, strings.Replace(verdict, "task-exec", invalid, 1), 409)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { put(id, verdict, 204) })
	}
	wg.Wait()
	manager.Close()
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store = reopen()
	defer store.Close()
	manager, handler = start()
	defer manager.Close()
	put(id, verdict, 204)
	put(id, `{"stage":"output","execution_id":"task-exec"}`, 409)
	put(id, `{"stage":"completed","execution_id":"helper"}`, 409)
	events, err := store.Events("", 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, ev := range events {
		if ev.Kind == "task.finished" {
			count++
			if ev.CellID != id || ev.ExecutionID != "task-exec" {
				t.Fatal(ev)
			}
		}
	}
	if count != 1 {
		t.Fatalf("expected one outcome after retries, got %d", count)
	}
}

type noImageBackend struct{ streamingBackend }

func (*noImageBackend) Prepare(context.Context, string, cell.Spec) (runtime.Prepared, error) {
	return runtime.Prepared{}, context.Canceled
}

func TestLegacyCellPreparationFailure(t *testing.T) {
	s, err := audit.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m, err := engine.New(s, &noImageBackend{})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	c, err := m.Create(context.Background(), cell.Spec{Image: "missing", Name: "sdk-task:" + strings.Repeat("a", 64)})
	if err == nil || c.ID == "" || c.State != "failed" {
		t.Fatalf("expected persisted failed Cell, got %+v, %v", c, err)
	}
	events, err := s.Events(c.ID, 0, 100)
	if err != nil || len(events) != 2 || events[1].Kind != "cell.prepare_failed" || events[1].Data.(map[string]any)["task"] != false {
		t.Fatalf("ordinary Cell incorrectly counted as an SDK task: %+v, %v", events, err)
	}
}
