# Run and investigate an SDK task

An SDK worker can delegate a single attempt to `cell-task`. The launcher creates a session, passes the payload to the image's handler, validates its output and cleans up. The worker still owns result publication and retries. A standalone launch does not submit a broker task.

For a walkthrough without a running host, [read a failed attempt offline](offline.md#read-a-failed-attempt).

## Run the echo handler

Use a verified **Linux installation** with the launcher and server at 0.2.0. Start in the release checkout root on that machine. In a Lima VM, first run `limactl shell relayna-cell` on the Mac, then `cd /opt/relayna-cell` in the guest. Lima setup copies the examples there. Use the absolute CLI path below on either Linux system.

```bash
/opt/relayna-cell/bin/cell-task --version
/opt/relayna-cell/bin/cell-server --version
sudo /opt/relayna-cell/bin/cell health
sudo /opt/relayna-cell/bin/cell stats
```

Require a healthy journal and a free slot. Build on the same rootful engine as the service. For a Podman installation, replace `sudo docker` with `sudo podman`. This build may download the base image. The handler runs without external network access.

```bash
sudo docker build -t relayna-cell/sdk-task:local examples/relayna-sdk-task
```

Keep the image and launcher flags in trusted configuration. Submit one synthetic request on stdin.

```bash
printf '%s\n' '{"task_id":"demo-1","attempt_id":"attempt-1","payload":{"value":"hello"}}' |
  sudo /opt/relayna-cell/bin/cell-task --image relayna-cell/sdk-task:local
echo "launcher exit $?"
```

Require exit zero, matching task and attempt IDs, `status` and `stage` both `completed`, and `result.echo.value` equal to `hello`. Save the **cell_id** and **execution_id**. Another invocation creates another Cell even with identical input. If the response is incomplete or an acknowledgement was lost, reconcile the journal and worker state before retrying.

## Resume after feedback

The [interactive summary example](https://github.com/Relayna/relayna-cell/tree/main/examples/interactive-summary) in the current checkout uses the 0.2.0 launcher. A trusted worker checkpoints the original text and the validated result outside the sandbox. After accepting a new bullet count it launches a fresh Cell with the same task ID and a new attempt ID. Keep each revision's Cell and execution IDs to investigate the attempts separately. A completed `task.finished` event covers that segment. The worker owns feedback, cancellation and final delivery.

## Filter search results

The [source filter example](https://github.com/Relayna/relayna-cell/tree/main/examples/conversation-filter) uses one offline attempt per source list. The launcher returns matching records in `result.sources`. An empty list is a successful result. A malformed source record makes the handler exit nonzero with a generic diagnostic. Look for a failed `task.finished` verdict at stage `execution` and confirm cleanup separately. The journal can contain successful output, including URLs and snippets.

## Inspect the journal

On the same Linux host or guest, substitute the full returned ID. For a session use its `id`. On the Mac, use `./scripts/cell` from the checkout in place of `sudo /opt/relayna-cell/bin/cell`.

```bash
cell_id='REPLACE_WITH_CELL_ID'
sudo /opt/relayna-cell/bin/cell inspect "$cell_id"
sudo /opt/relayna-cell/bin/cell events "$cell_id"
```

`events` writes one JSON object per line. Keep the raw records private. Arguments and workload output can contain sensitive data. With `jq` installed, narrow the view to control records and their outcomes.

```bash
sudo /opt/relayna-cell/bin/cell events "$cell_id" |
  jq -c 'select(.source == "control") |
    [.sequence, .event_kind, .execution_id,
     .data.exit_code, .data.status, .data.stage]'
```

| Evidence | Interpretation |
| --- | --- |
| `cell.requested`, `cell.prepared` | The server recorded the request and prepared runtime resources. If creation failed, look for `cell.prepare_failed` and its reason. Admission can fail before any ID is assigned. |
| `runtime` / `process.exec` | gVisor observed a process. Some records have no execution ID. Shell built-ins need not create processes. |
| `workload` / `output` | Text from the workload, even when the text resembles an audit envelope. Never treat it as a verdict. |
| `network` / `network.deny` or `task.inference` | Check the destination or decision and any status. A denied request and an upstream error need different fixes. |
| `execution.finished`, `execution.failed` | Match by execution ID. A recorded exit can be followed by failed delivery. Count that pair as one failed execution. |
| `cell.finished`, `cell.deleted` | Lifecycle and cleanup only. Check for `cell.cleanup_failed` or `audit.gap` before relying on the run. |
| `control` / `task.finished` | The SDK verdict for this Cell. Read `data.status` and `data.stage`. A completed verdict alone does not confirm worker delivery. |

To resume, pass the last seen numeric `sequence` to `events --after` before the Cell ID. Other Cells share the sequence space. Gaps between numbers in a filtered view are normal. Use the stable `event_id` to identify replayed records in [Grafana](dashboards.md).

## Decide whether to retry

- **Output failure after exit zero.** The executable at `/opt/relayna-cell/task` must write one UTF-8 JSON object of at most 256 KiB to stdout. Send diagnostics to stderr. Both streams may be audited.
- **Cleanup, artifact or audit failure.** Preserve the IDs. Check runtime cleanup, required files, available storage and journal health. If the launcher reports `outcome_audit`, the server may already have committed a verdict. Withhold the result until reconciled.
- **No verdict.** Ordinary sessions and contained agents have none. An older launcher or server, a killed launcher, or a journal failure can also leave no verdict. Do not infer success from a deleted Cell. For a 0.1.0 upgrade, update the server before the launcher. Historical events are never backfilled.

The [launcher contract and examples](https://github.com/Relayna/relayna-cell/blob/cell-v0.2.0/examples/relayna-sdk-task/README.md) cover stage codes, fixed profiles, artifact manifests and opt-in [Gateway](https://github.com/Relayna/relayna-gateway) inference. Keep broker and Gateway credentials outside workloads. For end-to-end delivery, correlate the attempt with the [SDK worker](https://github.com/Relayna/relayna-sdk) and [Spooltail](https://github.com/Relayna/relayna-spooltail).
