package client

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sarattha/relayna-cell/pkg/cell"
)

func TestCreateTaskNegotiationAndTypedFailure(t *testing.T) {
	const body = `{"error":"check image","cell_id":"test","code":"prepare_failed"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var legacy struct {
			Name string `json:"name"`
		}
		if r.Method != "POST" || r.URL.Path != "/v1alpha1/cells" || json.NewDecoder(r.Body).Decode(&legacy) != nil {
			t.Errorf("invalid creation request: %v", r)
		}
		if legacy.Name == "ordinary" {
			if r.URL.RawQuery != "" {
				t.Error("ordinary client opted in")
			}
			_ = json.NewEncoder(w).Encode(cell.Cell{ID: "ordinary"})
			return
		}
		if r.URL.Query().Get("task_outcome") != "1" {
			t.Error("missing negotiation")
		}
		w.WriteHeader(422)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	c := &Client{HTTP: &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}}}}
	defer c.HTTP.CloseIdleConnections()
	ctx := context.Background()
	if got, err := c.Create(ctx, cell.Spec{Name: "ordinary"}); err != nil || got.ID != "ordinary" {
		t.Fatal(got, err)
	}
	got, err := c.CreateTask(ctx, cell.Spec{Name: "task"})
	var api *APIError
	if got.ID != "" || !errors.As(err, &api) || api.Status != 422 || api.Code != "prepare_failed" || api.CellID != "test" || api.Error() != "API 422: "+body {
		t.Fatal(got, err)
	}
}
