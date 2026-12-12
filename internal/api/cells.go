package api

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/sarattha/relayna-cell/internal/engine"
	"github.com/sarattha/relayna-cell/pkg/cell"
)

func parseListOptions(raw string) (cell.ListOptions, error) {
	var opts cell.ListOptions
	params, err := url.ParseQuery(raw)
	if err != nil {
		return opts, fmt.Errorf("invalid Cell list query")
	}
	for name, values := range params {
		if len(values) != 1 || values[0] == "" {
			return opts, fmt.Errorf("expected one nonempty value for %q", name)
		}
		switch name {
		case "state":
			opts.State = values[0]
		case "after":
			opts.After = values[0]
		case "limit":
			opts.Limit, err = strconv.Atoi(values[0])
			if err != nil || opts.Limit == 0 {
				return opts, fmt.Errorf("limit must be 1–%d", cell.MaxListLimit)
			}
		default:
			return opts, fmt.Errorf("unknown Cell list parameter %q", name)
		}
	}
	return opts, opts.Validate()
}

func listCells(m *engine.Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		opts, err := parseListOptions(r.URL.RawQuery)
		if err != nil {
			failure(w, err, http.StatusBadRequest)
			return
		}
		cells, next, err := m.Store.CellPage(r.Context(), opts)
		if err != nil {
			failure(w, err, http.StatusInternalServerError)
			return
		}
		// Earlier servers silently returned all Cells for filtered requests.
		w.Header().Set("X-Cell-List-Version", "1")
		if next != "" {
			w.Header().Set("X-Next-Cursor", next)
		}
		write(w, cells)
	}
}
