package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"time"

	"github.com/sarattha/relayna-cell/pkg/cell"
	"github.com/sarattha/relayna-cell/pkg/client"
)

func (r *taskResponse) fail(stage, message string) {
	r.Status, r.Stage, r.Error = "failed", stage, message
	r.Result, r.ArtifactManifest = nil, ""
}

var serverCellID = regexp.MustCompile(`^[0-9a-f]{32}$`)

func (r *taskResponse) creationFailed(err, ctxErr error) {
	var api *client.APIError
	var transport *net.OpError
	switch {
	case ctxErr != nil:
		r.Error = "Cell creation was canceled or timed out. Check the Cell journal before retrying."
	case errors.As(err, &api):
		// A failed admission can have an ID even though no workload was started.
		// Keep it for investigation only. Never DELETE a Cell from an error body.
		if serverCellID.MatchString(api.CellID) {
			r.CellID = api.CellID
		}
		r.Error = cell.CreationMessage(api.Code)
		if r.Error == "" {
			r.Error = "Cell creation failed. Check the image, task profile and server configuration."
		}
	case errors.As(err, &transport) && transport.Op == "dial":
		r.Error = "Cell server is unreachable. Check the operator socket, service and permissions."
	default:
		r.Error = "Cell creation could not be confirmed. Check server health and the journal before retrying."
	}
}

// Reporting is independent of execution and cleanup cancellation. An
// interrupted reply may hide a committed record, so retry the same PUT once.
func reportOutcome(c *client.Client, result taskResponse) bool {
	body, err := json.Marshal(cell.TaskOutcomeRequest{Stage: result.Stage, ExecutionID: result.ExecutionID})
	if err != nil {
		return false
	}
	path := "/v1alpha1/cells/" + url.PathEscape(result.CellID) + "/task-outcome"
	for range 2 {
		ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
		res, err := c.Request(ctx, http.MethodPut, path, bytes.NewReader(body))
		if err == nil {
			res.Body.Close()
			cancel()
			return res.StatusCode == http.StatusNoContent
		}
		cancel()
		var api *client.APIError
		if errors.As(err, &api) && api.Status < 500 {
			break
		}
	}
	return false
}
