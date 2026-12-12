package audit

import (
	"bytes"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sarattha/relayna-cell/pkg/cell"
)

// Populate the pre-index schema without relying on the current Open or Emit.
func legacyJournal(t testing.TB, dir string, events ...string) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(dir, "cell.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE events(seq INTEGER PRIMARY KEY AUTOINCREMENT, body BLOB NOT NULL);
CREATE TABLE cells(id TEXT PRIMARY KEY, body BLOB NOT NULL);`)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if _, err := db.Exec("INSERT INTO events(body) VALUES(?)", []byte(event)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestIndexLegacyJournal(t *testing.T) {
	dir := t.TempDir()
	legacy := []string{
		`{"sequence":1,"event_id":"one","cell_id":"a","source":"workload","event_kind":"task.inference","data":{"decision":"spoofed"}}`,
		`{"sequence":2,"event_id":"two","source":"control","event_kind":"server.started"}`,
		`{"sequence":3,"event_id":"three","cell_id":"b","source":"network","event_kind":"task.inference","data":{"decision":"deny"}}`,
		`{"sequence":4,"event_id":"four","cell_id":"a","source":"network","event_kind":"task.inference","data":{"decision":"allow"}}`,
	}
	legacyJournal(t, dir, legacy...)
	for attempt := range 2 {
		s, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		for i, event := range legacy {
			var got []byte
			if err := s.db.QueryRow("SELECT body FROM events WHERE seq=?", i+1).Scan(&got); err != nil || !bytes.Equal(got, []byte(event)) {
				t.Fatalf("event %d changed: %q, %v", i+1, got, err)
			}
		}
		if attempt == 0 {
			if err := s.Emit("a", "", "control", "cell.deleted", nil); err != nil {
				t.Fatal(err)
			}
		}
		for _, test := range []struct {
			id    string
			after int64
			limit int
			want  string
		}{
			{"a", 0, 1, "[1]"}, {"a", 1, 2, "[4 5]"}, {"a", 5, 1, "[]"},
			{"b", 0, 10, "[3]"}, {"missing", 0, 10, "[]"},
			{"", 0, 3, "[1 2 3]"}, {"", 3, 0, "[4 5]"},
		} {
			rows, err := s.Events(test.id, test.after, test.limit)
			if err != nil {
				t.Fatal(err)
			}
			var seq []int64
			for _, row := range rows {
				seq = append(seq, row.Sequence)
			}
			if got := fmt.Sprint(seq); got != test.want {
				t.Fatalf("Events(%q,%d,%d) sequences %s, want %s", test.id, test.after, test.limit, got, test.want)
			}
		}
		got, err := s.TaskInference(t.Context(), "a")
		if err != nil || got.Truncated || len(got.Events) != 1 || got.Events[0].EventID != "four" || got.Events[0].Decision != "allow" {
			t.Fatalf("inference summary %+v, %v", got, err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestIndexMigrationRejectsMalformedJournal(t *testing.T) {
	dir := t.TempDir()
	legacyJournal(t, dir, "{")
	if s, err := Open(dir); err == nil {
		s.Close()
		t.Fatal("accepted malformed journal")
	} else if !strings.Contains(err.Error(), "prepare audit indexes") {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "cell.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var body string
	if err := db.QueryRow("SELECT body FROM events WHERE seq=1").Scan(&body); err != nil || body != "{" {
		t.Fatalf("legacy journal changed: %q, %v", body, err)
	}
}

func TestIndexedEventQueryPlans(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, test := range []struct {
		query string
		args  []any
		index string
	}{
		{eventsByCell, []any{"a", 1, 1000}, "events_cell_seq"},
		{inferenceByCell, []any{"a", taskInferenceSummaryLimit + 1}, "events_inference_cell_seq"},
	} {
		rows, err := s.db.Query("EXPLAIN QUERY PLAN "+test.query, test.args...)
		if err != nil {
			t.Fatal(err)
		}
		var plan string
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			plan += detail + "\n"
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(plan, "SEARCH events ") || !strings.Contains(plan, test.index) || strings.Contains(plan, "TEMP B-TREE") {
			t.Errorf("wanted ordered search on %s, got %s", test.index, plan)
		}
	}
}

func BenchmarkHistoryLookup(b *testing.B) {
	for _, size := range []int{1000, 100000, 1000000} {
		b.Run(fmt.Sprintf("rows=%d", size), func(b *testing.B) {
			s, err := Open(b.TempDir())
			if err != nil {
				b.Fatal(err)
			}
			defer s.Close()
			// Bulk-load unrelated history. The only match is the last row.
			_, err = s.db.Exec(`WITH RECURSIVE n(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM n WHERE i<?)
				INSERT INTO events(body) SELECT CAST(json_object('sequence',i,'cell_id',printf('%032x',i/25),
				'source','workload','event_kind','output','data',json_object('text',?)) AS BLOB) FROM n`, size-1, strings.Repeat("a", 128))
			if err != nil {
				b.Fatal(err)
			}
			if err := s.Emit("target", "", "network", cell.TaskInferenceEventKind, cell.TaskInferenceDecision{Decision: "allow"}); err != nil {
				b.Fatal(err)
			}
			b.Run("events", func(b *testing.B) {
				for b.Loop() {
					got, err := s.Events("target", 0, 1000)
					if err != nil || len(got) != 1 || got[0].Sequence != int64(size) {
						b.Fatalf("lookup: %+v, %v", got, err)
					}
				}
			})
			b.Run("inference", func(b *testing.B) {
				for b.Loop() {
					got, err := s.TaskInference(b.Context(), "target")
					if err != nil || len(got.Events) != 1 {
						b.Fatalf("inference: %+v, %v", got, err)
					}
				}
			})
		})
	}
}
