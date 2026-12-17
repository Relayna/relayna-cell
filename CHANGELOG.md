# Relayna Cell changelog

## 0.3.0 — 2026-12-17

- Run a [summary task](examples/interactive-summary/README.md) in a fresh Cell for each attempt. A trusted supervisor checkpoints revisions outside the sandbox so a worker can resume after feedback.
- [Filter sources](examples/conversation-filter/README.md) without network access. The handler drops invalid URLs, keeps the first record for each normalized URL and applies the keyword and result limit in that order.
- Refresh base packages in the filter and SDK sample images. Rebuild these images to pick up the fixes.
- The management API stays at `v1alpha1`. Existing launchers can run both examples.

## 0.2.0 — 2026-12-12

### Performance

- Filtered event replay and trusted inference lookups use SQLite indexes. Existing event bodies, IDs and numeric replay cursors are preserved.
- Startup reads active Cells to reconcile interrupted work. The manager releases completed instances after storing their terminal state. Historical inspection, deletion and delayed observer attribution remain available.
- Cell listings support state filters, bounded pages and exclusive ID cursors. An unfiltered listing still returns the full JSON array.

### Operator experience

- Use `cell help`, per-command `--help` and offline `--version` for the CLI, server and task launcher. Use `cell list --state active --format table` to find work quickly.
- Use `cell stats` to check active slots, journal health, hot export usage and SQLite storage. Use `cell stats CELL_ID` for an on-demand sample of a running container's memory and cumulative CPU time on supported local cgroup v2 hosts.
- Linux and Lima setup install the SDK task launcher. Linux checks the architecture of prebuilt binaries and prevents an upgrade from leaving a stale launcher.

### Task outcomes and dashboards

- Creation errors identify the next check and include the Cell ID when assigned. A failed preparation produces `cell.prepare_failed` when the journal is available.
- Compatible launchers and servers record a stage and verdict in `task.finished`. The server checks evidence and accepts matching retries. The launcher withholds an unconfirmed result and attempts to roll back exported artifacts.
- Grafana separates SDK task results, command exits, delivery errors and Cell cleanup. A successful command can still produce invalid task output. A deleted Cell can represent either verdict.
- The overview links to filtered investigations. It reports preparation failures, inference denials and errors, latest event time and p95 API exit time. Execution events carry `duration_ms`. Older records without timing are excluded from latency calculations.

### Build and verification

- Build with Go 1.26.12 or later. Refresh the Debian C library and OpenSSL packages in the Agents SDK image.
- Include the version, changelog and operator guides in Linux archives. Check the version against release tags before publishing.
- Collect cross-package Go statement coverage under the race detector. Run offline dashboard regression tests in CI alongside generation and Linux installer checks.

### Upgrading from 0.1.0

1. Schedule downtime and back up the journal. The first open builds indexes and requires temporary disk space. See [journal migration and measurements](docs/audit-performance.md).
2. Upgrade the server, CLI, launcher and Grafana dashboards together. The management API stays at `v1alpha1`. Mixed versions can lack task verdicts or live stats. The new CLI refuses filtered lists from older servers that ignore filters.
3. Check `cell --version`, `cell health` and `cell stats` on the operator host. Use the [CLI guide](docs/cli.md) and [dashboard guide](docs/dashboards.md) to investigate one attempt. Historical tasks do not gain backfilled verdicts.

## 0.1.0 — 2026-12-03

The initial [tagged release](https://github.com/Relayna/relayna-cell/releases/tag/cell-v0.1.0) includes gVisor Cells, the operator API, SDK task profiles, audit export, dashboards and standalone Linux bundles.
