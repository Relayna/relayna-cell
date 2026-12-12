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

## Verify the dashboards

Run these offline checks after editing `scripts/build-dashboards.py` and regenerating both JSON files with `python3 scripts/build-dashboards.py`.

```sh
python3 scripts/build-dashboards.py --check
python3 scripts/test-dashboards.py
```

For a live check, provision the generated dashboards and run the smoke test in a development deployment. Run `python3 scripts/check-dashboards.py` on macOS or pass `--base-url http://127.0.0.1:3000` on Linux. This checks all panels against Loki and reconciles whole-window counts with the raw envelopes for all Cells, one Cell and an empty selection. The verifier uses the last six hours and stops if it reaches the 5,000-record comparison limit.

For a repeatable scenario, `python3 scripts/test-dashboards.py --emit-fixture` prints synthetic NDJSON for a disposable test stack. Feed it only to an isolated Alloy input directory. The fixture includes six SDK attempts, one completion, five failures, one delivery error after exit zero, and a replay. Expect five API executions and 40% API success. The network panels should show one inference denial and two inference errors.
