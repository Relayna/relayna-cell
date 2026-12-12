package api

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/sarattha/relayna-cell/internal/engine"
	"github.com/sarattha/relayna-cell/pkg/cell"
)

func taskOutcomeRoute(mux *http.ServeMux, m *engine.Manager) {
	mux.HandleFunc("PUT /v1alpha1/cells/{id}/task-outcome", func(w http.ResponseWriter, r *http.Request) {
		var req cell.TaskOutcomeRequest
		r.Body = http.MaxBytesReader(w, r.Body, 1024)
		if decode(w, r, &req) != nil || !req.Valid() {
			failure(w, fmt.Errorf("invalid task outcome"), http.StatusBadRequest)
			return
		}
		err := m.RecordTaskOutcome(r.Context(), r.PathValue("id"), req)
		switch {
		case errors.Is(err, engine.ErrOutcomeConflict):
			failure(w, err, http.StatusConflict)
		case err != nil:
			failure(w, fmt.Errorf("task outcome audit unavailable"), http.StatusServiceUnavailable)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	})
}

func creationFailure(w http.ResponseWriter, id string, err error) {
	var reason *engine.CreationError
	if !errors.As(err, &reason) {
		// Preserve validation diagnostics for existing CLI and Go clients.
		failure(w, err, http.StatusUnprocessableEntity)
		return
	}
	body := map[string]string{"error": reason.Error(), "code": reason.Code}
	if id != "" {
		body["cell_id"] = id
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnprocessableEntity)
	write(w, body)
}
