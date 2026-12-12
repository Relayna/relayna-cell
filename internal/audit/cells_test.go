package audit

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/sarattha/relayna-cell/pkg/cell"
)

func TestCellHistoryIndexesAndStateChanges(t *testing.T) {
	dir := t.TempDir()
	legacyJournal(t, dir)
	db, err := sql.Open("sqlite", filepath.Join(dir, "cell.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("INSERT INTO cells VALUES('a',?)", []byte(`{"id":"a","container_id":"old","state":"running"}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	c, err := s.Cell("a")
	if err != nil || c.State != "running" {
		t.Fatalf("legacy row %+v: %v", c, err)
	}
	if _, err := s.Cell("missing"); !errors.Is(err, ErrCellNotFound) {
		t.Fatalf("missing Cell: %v", err)
	}
	if err := s.Save(cell.Cell{ID: "b", State: "preparing", ContainerID: "new"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(cell.Cell{ID: "c", State: "deleted"}); err != nil {
		t.Fatal(err)
	}
	active := cell.ListOptions{State: "active", Limit: 1}
	page, next, err := s.CellPage(t.Context(), active)
	if err != nil || len(page) != 1 || page[0].ID != "a" || next != "a" {
		t.Fatalf("initial page %+v cursor %q: %v", page, next, err)
	}
	c.State = "interrupted"
	if err := s.Save(c); err != nil {
		t.Fatal(err)
	}
	active.After = next
	page, next, err = s.CellPage(t.Context(), active)
	if err != nil || len(page) != 1 || page[0].ID != "b" || next != "" {
		t.Fatalf("resumed page %+v cursor %q: %v", page, next, err)
	}
	page, _, err = s.CellPage(t.Context(), cell.ListOptions{State: "running"})
	if err != nil || page == nil || len(page) != 0 {
		t.Fatalf("stale state %+v: %v", page, err)
	}
	all, err := s.Cells()
	if err != nil || len(all) != 3 || all[0].State != "interrupted" {
		t.Fatalf("all %+v: %v", all, err)
	}
	for container, want := range map[string]string{"old": "", "new": "b", "missing": ""} {
		if id, err := s.SessionCellID(container); err != nil || id != want {
			t.Errorf("container %q got %q, want %q: %v", container, id, want, err)
		}
	}
	if _, _, err := s.CellPage(t.Context(), cell.ListOptions{Limit: -1}); err == nil {
		t.Fatal("accepted invalid limit")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := s.CellPage(ctx, active); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled page: %v", err)
	}
}
