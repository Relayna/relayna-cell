package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sarattha/relayna-cell/internal/audit"
	"github.com/sarattha/relayna-cell/internal/engine"
	"github.com/sarattha/relayna-cell/internal/runtime"
	"github.com/sarattha/relayna-cell/pkg/cell"
)

type resourceBackend struct {
	streamingBackend
	sampleID string
	fail     bool
}

func (b *resourceBackend) Usage(ctx context.Context, id string) (runtime.Usage, error) {
	b.sampleID = id
	if _, ok := ctx.Deadline(); !ok || b.fail {
		return runtime.Usage{}, errors.New("sensitive host path")
	}
	return runtime.Usage{CPUUsageMicros: 123, MemoryBytes: 456}, nil
}

func TestUsageAndExecutionTiming(t *testing.T) {
	store, err := audit.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	b := &resourceBackend{streamingBackend: streamingBackend{started: make(chan struct{}), killed: make(chan struct{}), exitOnly: true}}
	m, err := engine.New(store, b)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	handler := Handler(m)
	get := func(path string, status int, body any) {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1alpha1/"+path, nil))
		if w.Code != status || strings.Contains(w.Body.String(), "sensitive") {
			t.Fatalf("GET %s: %d %s", path, w.Code, w.Body)
		}
		if body != nil {
			if err := json.Unmarshal(w.Body.Bytes(), body); err != nil {
				t.Fatal(err)
			}
		}
	}
	var server struct {
		Active  int         `json:"active_cells"`
		Limit   int         `json:"active_limit"`
		Journal audit.Usage `json:"journal"`
	}
	get("cells/missing/stats", 404, nil)
	c, err := m.Create(t.Context(), cell.Spec{Image: "test", CPU: 2, MemoryMiB: 128})
	if err != nil {
		t.Fatal(err)
	}
	get("stats", 200, &server)
	if server.Active != 1 || server.Limit != engine.MaxActiveCells || server.Journal.DatabaseBytes <= 0 || server.Journal.ExportBytes <= 0 || server.Journal.ExportLimitBytes != audit.MaxJournalBytes || !server.Journal.Healthy || b.sampleID != "" {
		t.Fatalf("server stats: %+v, sample %s", server, b.sampleID)
	}
	var sample struct {
		ID     string        `json:"cell_id"`
		Usage  runtime.Usage `json:"usage"`
		CPU    float64       `json:"cpu_limit"`
		Memory int64         `json:"memory_limit_bytes"`
	}
	path := "cells/" + c.ID + "/stats"
	get(path, 200, &sample)
	if sample.ID != c.ID || b.sampleID != c.ContainerID || sample.Usage.CPUUsageMicros != 123 || sample.Usage.MemoryBytes != 456 || sample.CPU != 2 || sample.Memory != 128<<20 {
		t.Fatalf("sample: %+v, runtime ID %s", sample, b.sampleID)
	}
	b.fail = true
	get(path, 503, nil)
	deliveryErr := errors.New("delivery failed")
	err = m.Exec(t.Context(), c.ID, cell.ExecRequest{Command: []string{"true"}, TimeoutSeconds: 5}, func(context.Context, cell.Frame) error { return deliveryErr }, true)
	if !errors.Is(err, deliveryErr) {
		t.Fatalf("exec: %v", err)
	}
	if err := m.Delete(c.ID); err != nil {
		t.Fatal(err)
	}
	get(path, 409, nil)
	get("stats", 200, &server)
	if server.Active != 0 {
		t.Fatalf("deleted Cell still active: %+v", server)
	}
	events, err := store.Events(c.ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	timings := map[string]string{}
	for _, event := range events {
		if event.Kind != "execution.finished" && event.Kind != "execution.failed" {
			continue
		}
		data, _ := event.Data.(map[string]any)
		ms, ok := data["duration_ms"].(float64)
		if !ok || ms < 0 {
			t.Fatalf("duration missing: %+v", event)
		}
		timings[event.Kind] = event.ExecutionID
	}
	if len(timings) != 2 || timings["execution.finished"] == "" || timings["execution.failed"] != timings["execution.finished"] {
		t.Fatalf("expected one exit and one failed delivery on same execution: %v", timings)
	}
}
