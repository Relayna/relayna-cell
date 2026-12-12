package cell

import "regexp"

const TaskProgram = "/opt/relayna-cell/task"

var taskAttemptName = regexp.MustCompile(`^sdk-task:[a-f0-9]{64}$`)

// TaskOutcomeRequest is sent only by the trusted launcher. Never accept
// workload text, identifiers, diagnostics or result data as audit fields.
type TaskOutcomeRequest struct {
	Stage       string `json:"stage"`
	ExecutionID string `json:"execution_id,omitempty"`
}

func (r TaskOutcomeRequest) Valid() bool {
	switch r.Stage {
	case "completed", "output", "artifact", "inference_audit":
		return r.ExecutionID != ""
	case "execution", "timeout", "canceled", "cleanup":
		return true
	default:
		// The server alone records preparation failures.
		return false
	}
}

// CreationMessage maps server codes to operator actions. The launcher must
// never forward arbitrary API, registry or transport error text to the SDK.
func CreationMessage(code string) string {
	switch code {
	case "prepare_failed":
		return "Cell preparation failed. Check the image and runtime on the Cell host."
	case "start_failed":
		return "Cell startup failed. Check the sandbox runtime on the Cell host."
	case "prepare_canceled":
		return "Cell preparation was canceled. Check the task timeout and server status."
	case "prepare_cleanup_failed":
		return "Cell preparation failed and cleanup was not confirmed. Inspect runtime resources."
	case "inference_unavailable":
		return "Task inference is unavailable. Check the Cell server inference configuration."
	case "capacity":
		return "Cell server is at capacity or shutting down. Check active Cells before retrying."
	case "audit_unavailable":
		return "Cell audit unavailable. Check server health and journal capacity."
	default:
		return ""
	}
}
