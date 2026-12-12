package engine

import (
	"context"
	"errors"
	"fmt"

	"github.com/sarattha/relayna-cell/pkg/cell"
)

// CreationError carries a safe diagnostic and a stable code for SDK callers.
type CreationError struct{ Code string }

func (e *CreationError) Error() string { return cell.CreationMessage(e.Code) }

func (m *Manager) preparationFailed(c cell.Cell, reason string) error {
	m.outcomeMu.Lock()
	defer m.outcomeMu.Unlock()
	err := m.emit(c.ID, "", "control", "cell.prepare_failed", map[string]any{
		"stage": "prepare", "reason": reason, "task": c.Spec.TaskOutcome,
	})
	if err == nil && c.Spec.TaskOutcome {
		err = m.taskFinished(c, "", "prepare")
	}
	if err != nil {
		return &CreationError{Code: "audit_unavailable"}
	}
	return &CreationError{Code: reason}
}

func (m *Manager) taskFinished(c cell.Cell, execID, stage string) error {
	status := "failed"
	if stage == "completed" {
		status = "completed"
	}
	return m.emit(c.ID, execID, "control", "task.finished", map[string]string{
		"status": status, "stage": stage, "name": c.Spec.Name,
	})
}

var ErrOutcomeConflict = errors.New("task outcome conflicts with existing Cell evidence")

// RecordTaskOutcome accepts the trusted launcher's validation and publication
// verdict. Check the immutable journal under a separate mutex so concurrent
// retries and retries after restart cannot record conflicting terminal facts.
func (m *Manager) RecordTaskOutcome(ctx context.Context, id string, req cell.TaskOutcomeRequest) error {
	if !req.Valid() {
		return ErrOutcomeConflict
	}
	m.outcomeMu.Lock()
	defer m.outcomeMu.Unlock()
	if err := m.Store.Healthy(); err != nil {
		return err
	}
	c, err := m.Get(id)
	if err != nil || !c.Spec.TaskOutcome {
		return ErrOutcomeConflict
	}
	ev, err := m.Store.TaskEvidence(ctx, id, req.ExecutionID)
	if err != nil {
		return fmt.Errorf("read task evidence: %w", err)
	}
	if ev.RecordedStage != "" {
		if ev.RecordedStage == req.Stage && ev.RecordedExecutionID == req.ExecutionID {
			return nil
		}
		return ErrOutcomeConflict
	}
	if c.State == "preparing" || req.ExecutionID != "" && !ev.Requested {
		return ErrOutcomeConflict
	}
	// A cleanup timeout can race teardown, but must not overtake a
	// preparation failure on a Cell which never ran.
	if !ev.Requested && !ev.Deleted && c.State != "running" {
		return ErrOutcomeConflict
	}
	// Only an unconfirmed cleanup may be reported before cell.deleted.
	if req.Stage != "cleanup" && (!ev.Deleted || c.State != "deleted") {
		return ErrOutcomeConflict
	}
	if req.Stage == "completed" && (!ev.ExitZero || ev.Failed || c.Error != "") {
		return ErrOutcomeConflict
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return m.taskFinished(c, req.ExecutionID, req.Stage)
}
