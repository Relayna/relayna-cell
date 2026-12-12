package api

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/sarattha/relayna-cell/internal/engine"
	"github.com/sarattha/relayna-cell/internal/runtime"
	"github.com/sarattha/relayna-cell/pkg/cell"
)

type usageReader interface {
	Usage(context.Context, string) (runtime.Usage, error)
}

// Sample only on an explicit operator request. Metrics collection never
// runs inside an execution, in the journal write path or as a polling job.
func statsRoutes(mux *http.ServeMux, m *engine.Manager) {
	mux.HandleFunc("GET /v1alpha1/stats", func(w http.ResponseWriter, r *http.Request) {
		active, _, err := m.Store.CellPage(r.Context(), cell.ListOptions{State: "active"})
		if err != nil {
			failure(w, fmt.Errorf("cannot read active Cells"), 500)
			return
		}
		usage, err := m.Store.Usage()
		if err != nil {
			failure(w, fmt.Errorf("cannot read journal storage sizes"), 500)
			return
		}
		write(w, map[string]any{"active_cells": len(active), "active_limit": engine.MaxActiveCells, "journal": usage, "sampled_at": time.Now().UTC()})
	})
	mux.HandleFunc("GET /v1alpha1/cells/{id}/stats", func(w http.ResponseWriter, r *http.Request) {
		item, err := m.Get(r.PathValue("id"))
		if err != nil {
			failure(w, err, 404)
			return
		}
		if item.State != "running" {
			failure(w, fmt.Errorf("live resource stats require a running Cell"), 409)
			return
		}
		reader, ok := m.Backend.(usageReader)
		if !ok {
			failure(w, fmt.Errorf("this runtime cannot report live usage"), 501)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		u, err := reader.Usage(ctx, item.ContainerID)
		if err != nil {
			failure(w, fmt.Errorf("live sample unavailable, check Cell state and host cgroup v2 layout"), 503)
			return
		}
		write(w, map[string]any{"cell_id": item.ID, "sampled_at": time.Now().UTC(), "usage": u,
			"cpu_limit": item.Spec.CPU, "memory_limit_bytes": item.Spec.MemoryMiB << 20})
	})
}
