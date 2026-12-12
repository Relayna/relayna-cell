package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sarattha/relayna-cell/internal/audit"
	"github.com/sarattha/relayna-cell/internal/engine"
	"github.com/sarattha/relayna-cell/pkg/cell"
)

func TestListCells(t *testing.T) {
	store, err := audit.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	m, err := engine.New(store, &streamingBackend{})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	for id, state := range map[string]string{"a": "running", "b": "deleted", "c": "preparing", "d": "failed", "e": "deleted"} {
		if err := store.Save(cell.Cell{ID: id, State: state}); err != nil {
			t.Fatal(err)
		}
	}
	handler := Handler(m)
	for _, tc := range []struct{ query, ids, next string }{
		{"", "abcde", ""}, {"limit=2", "ab", "b"}, {"limit=2&after=b", "cd", "d"}, {"limit=2&after=d", "e", ""},
		{"state=active", "ac", ""}, {"state=active&limit=1", "a", "a"}, {"state=active&limit=1&after=a", "c", ""},
		{"state=deleted&limit=2", "be", ""}, {"state=failed&after=c", "d", ""}, {"after=z", "", ""},
		{"state=exited", "", ""}, {"state=running&limit=1000", "a", ""},
	} {
		t.Run(tc.query, func(t *testing.T) {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1alpha1/cells?"+tc.query, nil))
			if w.Code != 200 || w.Header().Get("X-Cell-List-Version") != "1" || w.Header().Get("X-Next-Cursor") != tc.next {
				t.Fatalf("status %d, headers %v, body %s", w.Code, w.Header(), w.Body)
			}
			var list []cell.Cell
			if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || list == nil {
				t.Fatalf("expected JSON array: %s (%v)", w.Body, err)
			}
			var ids string
			for _, c := range list {
				ids += c.ID
			}
			if ids != tc.ids {
				t.Fatalf("IDs %q, want %q", ids, tc.ids)
			}
		})
	}
}

func TestListCellsRejectsInvalidQueries(t *testing.T) {
	// Reject errors before touching storage, even when decoding the query fails.
	handler := Handler(&engine.Manager{})
	for _, query := range []string{"limit=0", "limit=1001", "limit=-1", "limit=x", "limit=1&limit=2", "limit=", "state=unknown", "state=running&state=failed", "after=", "after=x%00", "after=%XX", "unexpected=x"} {
		w := httptest.NewRecorder()
		stage := httptest.NewRequest(http.MethodGet, "/v1alpha1/cells", nil)
		stage.URL.RawQuery = query
		handler.ServeHTTP(w, stage)
		if w.Code != 400 || !strings.Contains(w.Body.String(), `"error"`) {
			t.Errorf("query %q: status %d, body %s", query, w.Code, w.Body)
		}
	}
}

func TestHistoryLookupDistinguishesMissingCellFromStorageFailure(t *testing.T) {
	store, err := audit.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	handler := Handler(&engine.Manager{Store: store})
	check := func(path string, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1alpha1/cells"+path, nil))
		if w.Code != want {
			t.Errorf("GET %q returned %d, want %d", path, w.Code, want)
		}
	}
	check("/absent", http.StatusNotFound)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	check("/absent", http.StatusInternalServerError)
	check("?limit=1", http.StatusInternalServerError)
}
