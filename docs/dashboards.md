# Investigate a Cell

Open **Relayna Cell** in Grafana. On Linux, use [port 3000](http://127.0.0.1:3000/d/relayna-cell). The macOS Lima setup uses [port 3300](http://localhost:3300/d/relayna-cell).

1. Check **Latest matching event** and the time range. The default window covers one hour. Choose **All Cells** to clear the filter while keeping the window. If the selection is empty, widen the range and check that Alloy is delivering events to Loki. A quiet dashboard alone cannot establish service health.
2. In **SDK task results**, find a failed attempt and read its stage. Open the linked Cell ID for **Investigation**. For a session or contained agent, use the **Cell lifecycle** table instead. Both tables show up to 100 recent records, with repeated rows grouped.
3. Check **Network decisions**, **Lifecycle** and **API commands and results** for the selected Cell. Expand a row to inspect original fields or open **Raw audit events** at the bottom. Workload stdout and stderr are shown separately. The workload can print any text, including claims about its outcome.
4. Select **Overview** to retain the same Cell and time range. A known Cell ID can also be pasted into the filter, which accepts regular expressions. The default pattern `.*` matches every Cell.

## How to interpret the totals

| Panel | What it counts |
| --- | --- |
| SDK tasks completed or failed | Distinct Cells with a recorded `task.finished` verdict. Each SDK attempt uses its own Cell. A successful command may still fail output validation, cleanup or artifact export. Older launchers and interrupted attempts may have no verdict. |
| Preparation failures | Cells with `cell.prepare_failed`. An SDK preparation failure also counts as one failed task. Avoid adding those totals together. |
| API executions and success | Distinct execution IDs with a finish or failure, including file-transfer helpers. Success requires a zero exit without a failure in the selected range. If delivery of the exit frame fails, both records remain visible but count as a single execution error. |
| API exit time · p95 | The 95th percentile of reported durations on `execution.finished` records. Records without timing are excluded. Both finish and failure records can show duration in the command log. |
| Cell lifecycle states | Recorded finishes, preparation failures and interruptions. A deleted Cell only describes its lifecycle. Consult the SDK verdict for task success. |
| Destination denials | Proxy denials recorded as `network.deny`. |
| Inference denials and errors | Local inference denials have decision `deny`. Errors count `error` decisions and gateway results with a non-200 HTTP status. Look for the reason and status in Investigation. |

All panels reflect the events Loki has received in the selected range. The latest event uses its original timestamp. Whole-window counts deduplicate event IDs unless the panel counts distinct Cells or executions. Timing percentiles, the evidence-source breakdown and interval charts include replayed records. Charts may lag by one interval. The SQLite journal remains authoritative. If Loki has expired a record, use `cell events CELL_ID` from an authorized client.

## Recover missing history

First check [the retained events](cli.md#inspect-one-cell) for the same Cell ID and time range. Confirm the datasource, Alloy positions and Loki availability before considering replay. Keep Grafana and Loki on loopback. Grafana allows anonymous Viewer access.

- Workload text is nested inside a trusted envelope; it cannot supply audit provenance or indexed labels.
- Indexed labels are bounded: `service_name`, `environment`, and `source`. Cell, execution, and event IDs are structured metadata. Export filenames are removed from labels.
- Loki retains logs for seven days. SQLite is the authoritative journal; deleting a Cell never deletes its events.
- Export segments rotate at 8 MiB, with a 256 MiB journal-export budget. Filling it stops auditing and workload execution. The optional audit archive (server flags `--audit-archive-dir` and `--audit-hot-retention`) moves aged segments and releases the hot-export budget. Use a separate private directory and leave enough hot history for Alloy to catch up. Configure the flags on the existing service during downtime. Do not start a second server. SQLite retains the authoritative journal and needs its own disk and backup capacity.
- Alloy persists file positions and retries Loki delivery. This is not exactly-once delivery, and an Alloy crash can require replay. Event IDs remain stable during replay. The experimental Alloy Loki WAL is not required.
- Environment arrays are excluded from process events. Command arguments and workload output can still contain secrets; applications should avoid putting credentials there.

Schedule downtime and finish any active work before replay. Stop Cell, export committed events, then restart the server. Replace `0` with the last known good sequence to limit the replay. Zero replays all history. This ends active workloads, but leaves stored audit records intact. These commands run on macOS; on the Linux installation, run the `sudo ...` portions directly on the Linux machine:

```bash
limactl shell relayna-cell sudo systemctl stop cell-server
limactl shell relayna-cell sudo python3 /opt/relayna-cell/scripts/replay-audit.py --after 0
limactl shell relayna-cell sudo systemctl start cell-server
```

Expect a new replay file path. If replay fails, preserve the journal, check free space and resolve the error before trying again. After restart, verify health and compare event IDs in Grafana. Replay requires enough room within the export budget and may produce duplicate Loki entries. Do not delete the SQLite journal when rotating or archiving export files.

## Verify the dashboards

Dashboard definitions are generated by `scripts/build-dashboards.py` and checked into `deploy/observability/grafana/dashboards/`. On macOS, run `make dashboards-up` to regenerate and deploy only the dashboards without restarting Cell or the logging stack. Grafana's file provider applies them automatically; refresh an already-open dashboard tab afterward.

Run these offline checks from the repository root after editing `scripts/build-dashboards.py` and regenerating both JSON files with `python3 scripts/build-dashboards.py`.

```sh
python3 scripts/build-dashboards.py --check
python3 scripts/test-dashboards.py
```

For a live check, provision the generated dashboards and run the smoke test in a development deployment. Run `python3 scripts/check-dashboards.py` on macOS or pass `--base-url http://127.0.0.1:3000` on Linux. This checks all panels against Loki and reconciles whole-window counts with the raw envelopes for all Cells, one Cell and an empty selection. The verifier uses the last six hours and stops if it reaches the 5,000-record comparison limit.

For a repeatable scenario, `python3 scripts/test-dashboards.py --emit-fixture` prints synthetic NDJSON for a disposable test stack. Feed it only to an isolated Alloy input directory. The fixture includes six SDK attempts, one completion, five failures, one delivery error after exit zero, and a replay. Expect five API executions and 40% API success. The network panels should show one inference denial and two inference errors.
