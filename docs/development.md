# Development and verification

## Build the documentation

Use a source checkout containing `mkdocs.yml` and `requirements-docs.txt`. The 0.2.0 tag and its Linux packages predate the site. From the repository root with [uv](https://docs.astral.sh/uv/getting-started/installation/) installed, run:

```bash
uv run --no-project --with-requirements requirements-docs.txt mkdocs build --strict
```

Expect `Documentation built` and a generated `.state/docs/index.html`. The build replaces the contents of `.state/docs/`. Fix broken targets, anchors and navigation warnings before sharing. To preview locally, run the following command with a free loopback port and stop with Ctrl+C.

```bash
uv run --no-project --with-requirements requirements-docs.txt mkdocs serve --dev-addr 127.0.0.1:22587
```

Open `http://127.0.0.1:22587/`. Check the navigation, light and dark palettes, code copy buttons and search for `task.finished`. No site is published by these commands.

## Find the implementation

| Task | Paths from the repository root |
| --- | --- |
| Trace CLI flags and API calls | `cmd/cell`, `pkg/client`, `internal/api` |
| Check spec defaults, validation and version | `pkg/cell` |
| Trace admission, cleanup and execution delivery | `cmd/cell-server`, `internal/engine`, `internal/runtime` |
| Check file transfer or the SDK launcher | `cmd/cell-init`, `cmd/cell-task`, `examples/relayna-sdk-task` |
| Follow evidence and proxy decisions | `internal/observer`, `internal/network`, `internal/taskinference`, `internal/audit` |
| Check provisioning and dashboard sources | `scripts`, `deploy/runtime`, `deploy/observability` |

## Run local checks

From the repository root on macOS or Linux, use Make, Go 1.26.12+, a C compiler for the race detector and Python 3.10+. The following checks need no running Cell server.

```bash
make format-check # Go formatting
make lint         # Go vet
make test         # Go tests with the race detector and go vet
make coverage     # race tests with cross-package coverage in coverage.out
make dashboards-test # offline dashboard generation and fixture checks
python3 scripts/test-linux-setup.py # installer tests using temporary directories
python3 -m unittest discover -s examples/interactive-summary # handler and host checkpoint tests
python3 -m unittest discover -s examples/conversation-filter # offline source filtering
```

Expect successful Go tests, no formatting or vet diagnostics, matching dashboard JSON and passing Python tests. The coverage report is `coverage.out`.

## Verify a deployment

For native Linux, use `sudo python3 /opt/relayna-cell/scripts/verify-linux-setup.py` on the installed machine. Run these integration checks only from the Mac checkout with a dedicated Lima VM. The smoke test interrupts Loki and tests failure handling. Follow [Lima setup](macos.md) first.

```bash
make smoke      # real Linux VM, Docker, gVisor, Alloy, and Loki checks
make model-smoke # real Ollama + OpenAI Agents SDK checks (after model/image setup)
make dashboards-check # live panel queries and totals against raw Loki events
```

On branch pushes and pull requests, GitHub Actions checks Go formatting, runs
`go vet`, and runs the Go tests with the race detector. The run summary shows
overall Go statement coverage including generated protobuf code. The coverage artifact contains the raw
profile and an HTML report. The vulnerability scans check Go code and the
standard library on Linux AMD64 and ARM64, the locked Python dependencies,
and the Agents SDK image for fixable high or critical OS vulnerabilities.
The scans also run weekly.

See [standalone packaging](standalone-packaging.md) for publishing or
downloading a tagged Linux release.

The `make smoke` integration test checks both execution modes, workspace transfer, read-only root filesystem, approved inference access, denied destinations, direct network bypass, resource limits, real SecCheck process events, retained history, and recovery after restarting Loki. It uses a deterministic local inference fixture, not a downloaded model. It cleans up the Cells it creates.

The runtime and protobuf schema are pinned to gVisor `release-20261102.0`. Runtime archives and the Ubuntu base image have checked digests. Grafana, Alloy, and Loki have explicit version tags in `deploy/observability/compose.yaml`; dependency versions are recorded in `go.mod` and `go.sum`.
