package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/sarattha/relayna-cell/internal/audit"
	"github.com/sarattha/relayna-cell/internal/runtime"
	"github.com/sarattha/relayna-cell/pkg/cell"
)

func checkNoResidents(t *testing.T, m *Manager) {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.cells) != 0 || len(m.containers) != 0 {
		t.Fatalf("retained %d Cells and %d bindings", len(m.cells), len(m.containers))
	}
}

func TestRestartRecoversActiveCellsWithoutLoadingHistory(t *testing.T) {
	dir := t.TempDir()
	s, err := audit.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]string{"a": "preparing", "b": "running", "c": "exited", "d": "deleted", "e": "failed"}
	for id, state := range states {
		if err := s.Save(cell.Cell{ID: id, State: state, ContainerID: "old-" + id}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = audit.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m, err := New(s, &fakeBackend{})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	checkNoResidents(t, m)
	for id, state := range states {
		got, err := m.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := s.Events(id, 0, 10)
		if err != nil {
			t.Fatal(err)
		}
		if state == "running" || state == "preparing" {
			state = "interrupted"
			if len(rows) != 1 || rows[0].Kind != "cell.interrupted" {
				t.Fatalf("missing interruption %+v", rows)
			}
		} else if len(rows) != 0 {
			t.Fatalf("unexpected events for %s: %+v", id, rows)
		}
		if got.State != state {
			t.Errorf("Cell %s state %s, want %s", id, got.State, state)
		}
	}
	if err := m.Delete("b"); err != nil {
		t.Fatal(err)
	}
	if err := m.ObserverEvent("old-b", "process.exit", nil); err == nil {
		t.Fatal("accepted pre-restart observer")
	}
	if _, err := m.Get("missing"); !errors.Is(err, audit.ErrCellNotFound) {
		t.Fatalf("get: %v", err)
	}
	if err := m.Delete("missing"); !errors.Is(err, audit.ErrCellNotFound) {
		t.Fatalf("delete: %v", err)
	}
	checkNoResidents(t, m)
}

func TestDeleteRetainsHistoryAndDrainingObserver(t *testing.T) {
	m := managerForTest(t, &fakeBackend{})
	c, err := m.Create(t.Context(), cell.Spec{Image: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Delete(c.ID); err != nil {
		t.Fatal(err)
	}
	checkNoResidents(t, m)
	if err := m.ObserverEvent(c.ContainerID, "process.exit", nil); err != nil {
		t.Fatal(err)
	}
	if err := m.Delete(c.ID); err != nil {
		t.Fatal(err)
	}
	history, err := m.List()
	if err != nil || len(history) != 1 || history[0].ID != c.ID || history[0].State != "deleted" {
		t.Fatalf("list %+v: %v", history, err)
	}
	ev, err := m.Store.Events(c.ID, 0, 100)
	if err != nil || len(ev) < 2 || ev[len(ev)-2].Kind != "process.exit" || ev[len(ev)-1].Kind != "cell.deleted" {
		t.Fatalf("events %+v: %v", ev, err)
	}
	checkNoResidents(t, m)
}

type failedStartBackend struct{ fakeBackend }

func (*failedStartBackend) Start(context.Context, string) error { return errors.New("start failed") }

func TestFailedCreationLeavesQueryableHistory(t *testing.T) {
	m := managerForTest(t, &failedStartBackend{})
	c, err := m.Create(t.Context(), cell.Spec{Image: "test"})
	if err == nil || c.ID == "" {
		t.Fatalf("unexpected creation: %+v, %v", c, err)
	}
	checkNoResidents(t, m)
	got, err := m.Get(c.ID)
	if err != nil || got.State != "failed" || got.Error == "" {
		t.Fatalf("stored failure: %+v, %v", got, err)
	}
}

type deferredRemoval struct {
	fakeBackend
	started chan struct{}
	resume  chan struct{}
}

func (f *deferredRemoval) Remove(ctx context.Context, _ runtime.Prepared) error {
	close(f.started)
	select {
	case <-f.resume:
		return errors.New("injected removal failure")
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestInspectAndShutdownDuringDeletion(t *testing.T) {
	f := &deferredRemoval{started: make(chan struct{}), resume: make(chan struct{})}
	m := managerForTest(t, f)
	c, err := m.Create(t.Context(), cell.Spec{Image: "test"})
	if err != nil {
		t.Fatal(err)
	}
	deleted := make(chan error, 1)
	go func() { deleted <- m.Delete(c.ID) }()
	select {
	case <-f.started:
	case <-time.After(3 * time.Second):
		close(f.resume)
		t.Fatal("delete did not start cleanup")
	}
	closed := make(chan struct{})
	go func() { m.Close(); close(closed) }()
	inspected := make(chan error, 1)
	go func() { _, err := m.Get(c.ID); inspected <- err }()
	select {
	case err := <-inspected:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(3 * time.Second):
		t.Error("inspect blocked on runtime cleanup")
	}
	close(f.resume)
	select {
	case err := <-deleted:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("delete stuck")
	}
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown stuck")
	}
	got, err := m.Get(c.ID)
	if err != nil || got.State != "deleted" || !strings.HasPrefix(got.Error, "cleanup failed:") {
		t.Fatalf("lost cleanup error: %+v, %v", got, err)
	}
	checkNoResidents(t, m)
}
