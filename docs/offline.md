# Check the CLI without a server

Use this path to verify the client or learn how to read evidence on a machine without a Linux sandbox. No root access, VM, container engine, API socket, model or credentials are needed. Building from scratch requires Git, Make, Go 1.26.12 or newer and access to any uncached dependencies. The fixture also uses Python 3.10+ and `jq`.

## Build and inspect

From a parent directory on macOS or Linux, clone the release. For an existing checkout, run the last two commands from its root. A different revision may give different output.

```bash
git clone --branch cell-v0.2.0 https://github.com/Relayna/relayna-cell.git
cd relayna-cell
git rev-parse --short=7 HEAD
make build
```

Expect `4470e02` at the tag. Stay in the root for both exercises. In an interactive shell with exit-on-error disabled, request an invalid page size on purpose.

```bash
./bin/cell --version
./bin/cell help events
./bin/cell list --limit 0
echo "exit $?"
```

[![Cell 0.2.0 terminal showing events help and a rejected zero listing limit with exit code 1](assets/cell-0.2.0-cli.png)](assets/cell-0.2.0-cli.png)

*Cell 0.2.0 on macOS ARM64. The client rejects zero before sending a request.*

`events --after` takes a numeric sequence. `list --after` takes a Cell ID, and `list --limit` accepts 1–1000. The expected `exit 1` is local validation. A valid list request would require an authorized server. If the version differs, check your working directory and rebuild the intended checkout before troubleshooting the server.

## Read a failed attempt

Print the repository's synthetic dashboard fixture and select the attempt whose Cell ID begins with `d473`. The short prefix is unique in this fixture. Use full IDs for real investigations.

```bash
./bin/cell --version
python3 scripts/test-dashboards.py --emit-fixture |
  jq -c 'select(.cell_id | startswith("d473")) |
    [.sequence, .source, .event_kind,
     (.data.text // .data.exit_code // .data.status), .data.stage]'
```

[![Cell 0.2.0 fixture shows invalid workload output at sequence 16, command exit zero at 17, deletion at 19 and a failed task at 20](assets/cell-0.2.0-evidence.png)](assets/cell-0.2.0-evidence.png)

*Terminal output from the offline fixture at `4470e02`. Each row shows sequence, source, event kind, selected value and stage. `null` means the selected field is absent.*

Read the last five rows together. The workload printed `Invalid output` instead of a JSON object. Its command exited zero, and the Cell was cleaned up. The control record at sequence 20 still reports `failed` at stage `output`. Check the handler's stdout contract before attempting another run.

Both images capture live Bash terminal sessions with the locally built release CLI. The second uses synthetic events from `scripts/test-dashboards.py`. Neither command sequence starts a workload or tests delivery to Loki.

## Continue on a sandbox host

Choose [Linux](linux-setup.md) or [macOS with Lima](macos.md), run the platform verifier, then [create a session](session.md) or [run one SDK attempt](evidence.md). If the host cannot meet the prerequisites, stop here.
