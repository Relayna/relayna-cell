package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/sarattha/relayna-cell/pkg/cell"
)

var ErrCellNotFound = errors.New("Cell not found")

func (s *Store) Cell(id string) (cell.Cell, error) {
	var c cell.Cell
	var body []byte
	err := s.db.QueryRow("SELECT body FROM cells WHERE id=?", id).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrCellNotFound
	}
	if err != nil {
		return c, err
	}
	err = json.Unmarshal(body, &c)
	return c, err
}

// SessionCellID lets a draining observer deliver records after runtime cleanup
// without accepting identities from before the server restart.
func (s *Store) SessionCellID(container string) (string, error) {
	var id string
	err := s.db.QueryRow("SELECT id FROM cells WHERE "+containerID+"=? AND rowid>? ORDER BY rowid DESC LIMIT 1", container, s.priorCellRow).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

func (s *Store) Cells() ([]cell.Cell, error) {
	cells, _, err := s.CellPage(context.Background(), cell.ListOptions{})
	return cells, err
}

// CellPage queries only the requested range. Fetching one extra row avoids
// a separate count and distinguishes a full last page from a partial result.
func (s *Store) CellPage(ctx context.Context, opts cell.ListOptions) ([]cell.Cell, string, error) {
	if err := opts.Validate(); err != nil {
		return nil, "", err
	}
	query := "SELECT body FROM cells WHERE 1"
	var args []any
	if opts.After != "" {
		query += " AND id>?"
		args = append(args, opts.After)
	}
	switch opts.State {
	case "":
	case "active":
		query += " AND " + cellState + " IN ('running','preparing')"
	default:
		query += " AND " + cellState + "=?"
		args = append(args, opts.State)
	}
	query += " ORDER BY id"
	if opts.Limit > 0 {
		query += " LIMIT ?"
		args = append(args, opts.Limit+1)
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	out := []cell.Cell{}
	var next string
	for rows.Next() {
		if opts.Limit > 0 && len(out) == opts.Limit {
			next = out[len(out)-1].ID
			break
		}
		var b []byte
		if err = rows.Scan(&b); err != nil {
			return nil, "", err
		}
		var c cell.Cell
		if err = json.Unmarshal(b, &c); err != nil {
			return nil, "", err
		}
		out = append(out, c)
	}
	return out, next, rows.Err()
}
