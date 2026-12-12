# Audit history and Cell listings

## Upgrading an existing server

On first open, the server builds SQLite indexes for Cell events, trusted
inference decisions, Cell state and runtime identity. Subsequent opens reuse
them. The migration preserves the original JSON bodies, event IDs, sequence
cursors and exported files. Existing readers can continue to read the same
tables. Journal commits and export synchronization keep their existing order.

Back up the journal before an upgrade and allow time and disk space for the
initial index build, including SQLite temporary files and the write-ahead log.
Build time and extra space depend on retained history. If the journal contains
malformed JSON or storage fills during indexing, startup reports
`prepare audit indexes` and rolls back index creation. Check free space,
preserve the original database and restore a verified backup if necessary.
Index creation can safely run again. Archiving exported segments releases
space in the export budget. The SQLite database and its indexes still grow
with retained history.

The manager reads only running and preparing Cells at startup to record
interruptions. Once cleanup finishes and the terminal state is saved,
inspection and deletion use the persisted row. A late observer record can
still resolve its runtime identity for Cells created since the journal was
opened. Cell rows are retained and updated in place. Avoid modifying the
database externally while the server is running.

## Querying the operator API

`GET /v1alpha1/cells` continues to return a JSON array in ascending Cell ID
order. With no parameters it includes all historical rows. Use bounded pages
for large journals.

| Parameter | Meaning |
| --- | --- |
| `state` | Choose `active` for running and preparing Cells together, or select `running`, `preparing`, `exited`, `failed`, `deleted` or `interrupted`. Omit to include all states. |
| `limit` | Request 1–1000 rows. Omit to return all matches. |
| `after` | Resume after the last returned ID, exclusive. |

For example, on the Linux server, inspect the first 25 failed Cells and
include the response headers.

```sh
sudo curl -i --unix-socket /run/relayna-cell/api.sock \
  'http://cell/v1alpha1/cells?state=failed&limit=25'
```

Check for `X-Cell-List-Version: 1` before relying on filters. Older servers
may ignore the query parameters and send an unfiltered list. If
`X-Next-Cursor` is present, pass that ID as `after` with the same state
filter and page size. Stop when the header is absent. IDs are opaque and
not chronological. Each request sees the current stored state, so restart
the listing to see newly inserted IDs that sort before a previous cursor.
Invalid, empty, repeated or unsupported parameters return HTTP 400.

The separate `GET /v1alpha1/events` endpoint still uses an integer sequence
cursor. Filtering by `cell_id` preserves global sequence numbers, including
gaps due to other Cells.

## Measuring history lookup cost

Run the read benchmark on a machine with space for a temporary million-row
journal and its indexes. It creates fresh databases, populates unrelated
history, then times queries for one matching event at the end.

```sh
go test ./internal/audit -run '^$' -bench BenchmarkHistoryLookup -benchmem
```

Compare the 1,000, 100,000 and 1,000,000 row cases on the same machine.
Database setup is excluded from the timed loops. The benchmark measures
in-process reads. Migration time, write latency, export throughput and
sandbox startup require separate measurements on the intended deployment.
The test suite also checks SQLite query plans to catch accidental scans.

Measure initial startup independently with a single timed open per size.

```sh
go test ./internal/audit -run '^$' -bench BenchmarkLegacyIndexBuild -benchtime=1x
```

One local Apple M1 Pro run with Go 1.26.12 took 0.23 s for 100,000 synthetic
events and 2.26 s for 1,000,000. The closed database grew by 4.29 MiB and
43.39 MiB respectively. The fixture groups 25 workload events per Cell with
128-byte messages and no inference decisions. Different event sizes and
inference density change this cost. The size difference excludes peak disk
use for temporary files and WAL. Repeat on representative storage before
planning a maintenance window.

The race suite also checks eight concurrent writers during export archival
and indexed replay after a process exits without closing its SQLite journal.
