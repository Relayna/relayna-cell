# Cell operator CLI

Use `sudo cell` on the dedicated Linux host or `./scripts/cell` from the macOS checkout. The examples below use the installed Linux command. Help and version checks run locally and need no server.

```sh
cell --version
cell help
cell help list
cell exec --help
sudo cell health
```

Global connection options precede the command. Choose the default Unix socket, a different `--socket PATH`, or `--lima VM`. Place command options before positional arguments. Use `--` after the Cell ID to separate a workload command from Cell options.

The default socket is `/run/relayna-cell/api.sock`. Access grants operator authority. Keep it root-only. A healthy 0.2.0 server returns `status` of `ok` and `api_version` of `v1alpha1`. Use the platform verifier to check gVisor and downstream delivery.

## Find work

Substitute the cursor printed on stderr for `LAST_CELL_ID` only when another page exists.

```sh
sudo cell list --state active --format table
sudo cell list --state failed --limit 25 --format table
sudo cell list --state failed --limit 25 --after LAST_CELL_ID --format table
```

`active` includes preparing and running Cells. Exact states are `preparing`, `running`, `exited`, `failed`, `interrupted` and `deleted`. The state describes the Cell lifecycle. A deleted Cell may have hosted a successful or failed task.

The default `cell list` still writes the full JSON array to stdout. Use `--format json` explicitly in scripts or `--format table` for the ID, state, name, image and UTC creation time. The table escapes control characters. Filtering and pagination require a server with list support. A client connected to an older server rejects filtered results so that it cannot accidentally present all Cells as active.

Pages run in ascending Cell ID order. Use `--limit` with 1–1000 and keep the same filter when continuing. If more rows exist, the CLI prints the next `--after` value on stderr. Scripts can use the last ID of a full page and stop on a short or empty page. This is a live view, so changes during pagination can affect which rows appear.

## Inspect one Cell

Replace `CELL_ID` with a full ID from `create` or `list`. Use `events CELL_ID` for all retained records. The example cursor skips sequences through 100. Press Ctrl+C to end a follow.

```sh
sudo cell inspect CELL_ID
sudo cell events --after 100 CELL_ID
sudo cell events --follow CELL_ID
```

To run a new command in a running session with Python available:

```sh
sudo cell exec --timeout 30 CELL_ID -- python --version
```

`events` emits newline-delimited JSON. Its cursor is a numeric event sequence, independent of the ID cursor used by `list`. The execution command forwards stdout, stderr and the process exit status. A command timeout stops the Cell. Download required files before deletion or expiry.

If the connection fails, verify the service with `sudo systemctl status cell-server` on Linux. On macOS, check `limactl list` and run `./scripts/cell health` from the host.

## Check capacity and live usage

```sh
sudo cell stats
sudo cell stats CELL_ID
```

The first command reads `GET /v1alpha1/stats`. It reports the current count of preparing and running Cells, the admission limit and journal health. Only live export bytes count toward the 256 MiB export budget. SQLite and WAL file sizes are separate. Leave additional space for archives, indexes and temporary files. The sample is a snapshot, so values may change during a request.

Compare `active_cells` with `active_limit`, then check `journal.healthy`, `journal.export_bytes` and `journal.export_limit_bytes`. If auditing fails, pause work, preserve the journal and [check export storage](dashboards.md#recover-missing-history).

The second command reads `GET /v1alpha1/cells/{id}/stats` for a running Cell. Compare `usage.memory_bytes` with `memory_limit_bytes`. CPU usage is cumulative microseconds for the container cgroup, including runtime overhead. To estimate average CPU cores consumed, divide the change in `usage.cpu_usage_usec` by elapsed microseconds between two samples. Compare that value with `cpu_limit`.

The server reads host cgroup v2 counters only on request. It retains no sample history. Docker and Podman must be local, and the host cgroup path must identify the container by full ID. Stopped Cells return HTTP 409. Unavailable samples return 503 for missing controllers, unrecognized layouts or runtime errors. Check the Cell state and the server host before retrying.

New `execution.finished` and `execution.failed` events carry `duration_ms`, measured from the start of request journaling to the corresponding event. A failure can include cancellation and teardown. A failed exit delivery can follow a recorded exit for the same execution ID. Count those as one execution.
