package audit

import (
	"context"
	"encoding/json"

	"github.com/sarattha/relayna-cell/pkg/cell"
)

// TaskEvidence contains only server-side control facts. Workload output,
// network events and /cell-init file transfers cannot attest task success.
type TaskEvidence struct {
	Requested, ExitZero, Failed, Deleted bool
	RecordedStage, RecordedExecutionID   string
}

func (s *Store) TaskEvidence(ctx context.Context, id, executionID string) (TaskEvidence, error) {
	var evidence TaskEvidence
	rows, err := s.db.QueryContext(ctx, `SELECT body FROM events
WHERE json_extract(CAST(body AS TEXT),'$.cell_id')=?
AND json_extract(CAST(body AS TEXT),'$.source')='control'
AND json_extract(CAST(body AS TEXT),'$.event_kind') IN
('execution.requested','execution.finished','execution.failed','cell.deleted',
 'cell.cleanup_failed','cell.prepare_failed','audit.gap','task.finished')
ORDER BY seq`, id)
	if err != nil {
		return evidence, err
	}
	defer rows.Close()
	for rows.Next() {
		var b []byte
		var event struct {
			Kind        string `json:"event_kind"`
			ExecutionID string `json:"execution_id"`
			Data        struct {
				Command  []string `json:"command"`
				ExitCode *int     `json:"exit_code"`
				Stage    string   `json:"stage"`
			} `json:"data"`
		}
		if err := rows.Scan(&b); err != nil {
			return evidence, err
		}
		if err := json.Unmarshal(b, &event); err != nil {
			return evidence, err
		}
		switch event.Kind {
		case "task.finished":
			evidence.RecordedStage, evidence.RecordedExecutionID = event.Data.Stage, event.ExecutionID
		case "cell.deleted":
			evidence.Deleted = true
		case "cell.cleanup_failed", "cell.prepare_failed", "audit.gap":
			evidence.Failed = true
		case "execution.requested":
			cmd := event.Data.Command
			if event.ExecutionID == executionID && len(cmd) == 1 && cmd[0] == cell.TaskProgram {
				evidence.Requested = true
			}
		case "execution.finished":
			if event.ExecutionID == executionID && event.Data.ExitCode != nil && *event.Data.ExitCode == 0 {
				evidence.ExitZero = true
			}
		case "execution.failed":
			evidence.Failed = true
		}
	}
	return evidence, rows.Err()
}
