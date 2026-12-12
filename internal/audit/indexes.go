package audit

import (
	"database/sql"

	"github.com/sarattha/relayna-cell/pkg/cell"
)

// The original journal stores JSON text as BLOBs. Explicit casts keep the
// interpretation unambiguous on SQLite versions that also recognize JSONB.
// SQLite needs the same expressions in the indexes and their queries.
const cellState = `json_extract(CAST(body AS TEXT),'$.state')`
const containerID = `json_extract(CAST(body AS TEXT),'$.container_id')`
const eventCellID = `json_extract(CAST(body AS TEXT),'$.cell_id')`
const inferenceFilter = `json_extract(CAST(body AS TEXT),'$.source')='network'
	AND json_extract(CAST(body AS TEXT),'$.event_kind')='` + cell.TaskInferenceEventKind + `'`

// Existing databases gain indexes on first open, without rewriting event
// bodies, changing cursors, or touching exports. Fail closed on invalid JSON.
func prepareIndexes(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.Exec(`CREATE INDEX IF NOT EXISTS events_cell_seq ON events(` + eventCellID + `,seq);
CREATE INDEX IF NOT EXISTS events_inference_cell_seq ON events(` + eventCellID + `,seq) WHERE ` + inferenceFilter + `;
CREATE INDEX IF NOT EXISTS cells_state_id ON cells(` + cellState + `,id);
CREATE INDEX IF NOT EXISTS cells_container ON cells(` + containerID + `);`)
	if err != nil {
		return err
	}
	return tx.Commit()
}
