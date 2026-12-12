package audit

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sarattha/relayna-cell/pkg/cell"
)

func TestArchiveWithConcurrentWriters(t *testing.T) {
	dir, archive := t.TempDir(), t.TempDir()
	if err := os.Chmod(archive, 0700); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	const writers, rounds = 8, 4
	var wg sync.WaitGroup
	for i := range writers {
		wg.Go(func() {
			for j := range rounds {
				if err := s.Emit(fmt.Sprint(i), "", "control", "test", j); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	for range rounds {
		if err := s.ArchiveExports(archive, time.Now().Add(time.Hour)); err != nil {
			t.Error(err)
		}
	}
	wg.Wait()
	if err := s.ArchiveExports(archive, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	events, err := s.Events("", 0, 1000)
	if err != nil || len(events) != writers*rounds {
		t.Fatalf("got %d events, %v", len(events), err)
	}
	files, err := filepath.Glob(filepath.Join(archive, "events-*.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, path := range files {
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			var e cell.Event
			if err := json.Unmarshal(scanner.Bytes(), &e); err != nil {
				t.Fatal(err)
			}
			if count >= len(events) || e.ID != events[count].ID || e.Sequence != int64(count+1) {
				t.Fatalf("unexpected export at %d: %+v", count, e)
			}
			count++
		}
		if err := scanner.Err(); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	if count != len(events) || s.total != 0 {
		t.Fatalf("archived %d of %d events, %d hot bytes", count, len(events), s.total)
	}
}

func TestUncleanJournalRestart(t *testing.T) {
	const key = "CELL_AUDIT_TEST_CHILD_DIR"
	if dir := os.Getenv(key); dir != "" {
		s, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Emit("a", "", "control", "before", nil); err != nil {
			t.Fatal(err)
		}
		os.Exit(22) // Exit before Store.Close can checkpoint the WAL.
	}
	dir := t.TempDir()
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestUncleanJournalRestart$")
	cmd.Env = append(os.Environ(), key+"="+dir)
	var exit *exec.ExitError
	if out, err := cmd.CombinedOutput(); !errors.As(err, &exit) || exit.ExitCode() != 22 {
		t.Fatalf("journal helper: %v %s", err, out)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Emit("a", "", "control", "after", nil); err != nil {
		t.Fatal(err)
	}
	rows, err := s.Events("a", 0, 2)
	if err != nil || len(rows) != 2 || rows[0].Kind != "before" || rows[1].Kind != "after" || rows[1].Sequence != 2 {
		t.Fatalf("recovered rows: %+v, %v", rows, err)
	}
}

// Use -benchtime=1x to measure one initial open per history size.
func BenchmarkLegacyIndexBuild(b *testing.B) {
	for _, size := range []int{100000, 1000000} {
		b.Run(fmt.Sprintf("rows=%d", size), func(b *testing.B) {
			b.StopTimer()
			for range b.N {
				dir := b.TempDir()
				legacyJournal(b, dir)
				path := filepath.Join(dir, "cell.db")
				db, err := sql.Open("sqlite", path)
				if err != nil {
					b.Fatal(err)
				}
				_, err = db.Exec(`WITH RECURSIVE n(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM n WHERE i<?)
					INSERT INTO events(body) SELECT CAST(json_object('sequence',i,'cell_id',printf('%032x',i/25),
					'source','workload','event_kind','output','data',json_object('text',?)) AS BLOB) FROM n`, size, strings.Repeat("a", 128))
				if err != nil {
					b.Fatal(err)
				}
				if err := db.Close(); err != nil {
					b.Fatal(err)
				}
				before, err := os.Stat(path)
				if err != nil {
					b.Fatal(err)
				}
				b.StartTimer()
				s, err := Open(dir)
				b.StopTimer()
				if err != nil {
					b.Fatal(err)
				}
				if err := s.Close(); err != nil {
					b.Fatal(err)
				}
				after, err := os.Stat(path)
				if err != nil {
					b.Fatal(err)
				}
				b.ReportMetric(float64(after.Size()-before.Size())/(1<<20), "MiB-added")
				if err := os.RemoveAll(dir); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
