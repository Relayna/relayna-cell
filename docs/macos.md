# Run Cell on macOS with Lima

Use the dedicated Linux VM for sandbox execution. Start from the Mac terminal. If you already have the release checkout, skip the clone and run the Make targets from its root. After installing the tools, check `limactl list` before provisioning. If a VM named `relayna-cell` already exists, confirm its ownership and purpose before using it.

## 1. Prepare the Mac

The supplied VM configuration targets **Apple Silicon** and allocates **4 CPUs, 8 GiB RAM, and a 40 GiB sparse disk**. Have that memory and disk capacity available. Install Xcode Command Line Tools for Git and Make (`xcode-select --install` if needed), then [Homebrew](https://docs.brew.sh/Installation) and the host tools:

```bash
brew install go lima python
go version          # Go 1.26.12 or newer
limactl --version   # Lima 2 or newer
python3 --version
```

[Lima's installation guide](https://lima-vm.io/docs/installation/) covers other installation methods. This workflow uses Docker inside its own Linux VM. Docker Desktop can remain installed, but Cell does not use its daemon. The VM does not mount your Mac home directory or project files.

## 2. Create the VM and install Cell

Run these commands **in a macOS terminal**. If you already have the checkout, enter it and start at `make vm-up`. Run `make install` only after the VM starts successfully.

```bash
git clone --branch cell-v0.2.0 https://github.com/Relayna/relayna-cell.git
cd relayna-cell
make vm-up
make install
```

`make vm-up` creates and starts the `relayna-cell` Lima VM. Its provisioning script downloads Ubuntu and installs Docker Engine, Compose, and Linux utilities **inside that dedicated VM**. `make install` builds the native Mac CLI and Linux ARM64 binaries, copies deployment files into the VM, installs gVisor, configures the network guard, starts Cell, and provisions **Alloy, Loki, Grafana, the datasource, and both dashboards**.

This macOS shortcut uses a fixed Docker deployment; it does **not** present the Linux installer's engine-selection menu. To choose Podman or a different inference profile from a Mac, prepare a separate Linux VM and follow [the Linux installer](linux-setup.md) inside it. Keep that installation separate from the `make install` workflow.

## 3. Verify the VM and open Grafana

From the checkout root on **macOS**, use only the dedicated development VM. The smoke test deliberately interrupts logging and stops and starts Loki. Finish any other work in the VM first.

```bash
limactl list
./scripts/cell health
make smoke
```

Expect `relayna-cell` to show `Running`. The health command connects over Lima SSH to the root-only Unix API in the VM. `make smoke` runs real sandbox, policy, audit, and Loki recovery checks and cleans up its test Cells.

Wait for `ALL INTEGRATION CHECKS PASSED` before continuing. If a check fails, stop and inspect the service logs under [stop, resume, or update](#5-stop-resume-or-update). In Grafana, both **Relayna Cell** (overview) and **Relayna Cell · Investigation** dashboards should be available; the smoke test supplies initial activity to inspect.

Open the [overview](http://localhost:3300/d/relayna-cell) or [audit dashboard](http://localhost:3300/d/relayna-cell-audit) on the Mac. Lima forwards Grafana's guest port 3000 to **localhost:3300** on macOS, with anonymous Viewer access. Grafana is the only application port forwarded to the Mac; management uses Lima's SSH transport to reach the root-only Unix socket.

Continue with [your first session](session.md) on the Mac. To inspect Linux directly:

```bash
# Run on macOS to enter the guest.
limactl shell relayna-cell

# Now inside Linux.
uname -s
sudo systemctl status cell-server
exit
```

After `exit`, you are back on macOS. Run `limactl`, project `make` targets, and `./scripts/cell` on the **Mac**, not inside the guest. A `limactl: command not found` message inside the VM means you are already in Linux.

## 4. Optionally add Ollama and test the agent framework

From the project directory **on macOS**, after the base checks pass:

```bash
make inference-up   # start Ollama + gateway and download Qwen3 4B Instruct
make agents-build   # build the OpenAI Agents SDK example image
make model-smoke    # test delegated tools and a complete contained agent
```

This path uses the VM's CPU and stores the model in a persistent Docker volume. It does not require an OpenAI API key. See [Local Ollama and OpenAI Agents SDK](#local-ollama-and-openai-agents-sdk) for model details, expected results, and inspection commands.

## 5. Stop, resume, or update

Run these commands **on macOS** after collecting any needed files and finishing active work:

```bash
limactl stop relayna-cell    # stop the VM without deleting its disk
limactl start relayna-cell   # resume the existing VM
./scripts/cell health

# Inspect the Cell service's logs inside the VM.
limactl shell relayna-cell sudo journalctl -u cell-server -n 100 --no-pager
```

To update Cell, check out the intended version and rerun `make install` on the Mac. It stops active Cells and restarts Docker in the dedicated VM; stored audit records and named data volumes remain. Use `make dashboards-up` when only the dashboard definitions need updating.

## Troubleshooting

- If `limactl` is missing, confirm you are in a Mac terminal and that Homebrew's binaries are on your path. For a stopped VM, run `limactl start relayna-cell` and repeat `./scripts/cell health`.
- If the VM is running but health fails, inspect `cell-server` in the guest. Avoid recreating the VM while you need its journal.
- If Grafana is unavailable on port 3300, check the guest containers with `limactl shell relayna-cell sudo docker compose -f /opt/relayna-cell/deploy/observability/compose.yaml ps`. Keep anonymous Viewer access on loopback.

## Local Ollama and OpenAI Agents SDK

After the three optional Make targets above, expect `PASS delegated`, `PASS contained` and finally `ALL REAL-MODEL CHECKS PASSED`.

The model is approximately 2.5 GB. Inference runs on the VM's CPU in a shared Ollama container outside gVisor, capped at 2 CPUs and 4 GiB memory. Model files persist in a Docker volume. The official Ollama image includes additional runtime libraries, so its image download is larger than the model. No OpenAI API key is needed: the SDK uses its Chat Completions adapter with an explicit local endpoint, and OpenAI tracing and Ollama cloud features are disabled.

The first agent framework is **OpenAI Agents SDK for Python**, pinned to `0.24.0`. Its `shell` function either submits an execution through Cell's API or starts a child process when the entire agent is already inside Cell. The real-model test asks the model to implement `add(a, b)` in `/workspace/add.py`, run a test, and finish. Separate assertions check the generated function with several inputs. A response without an actual tool call fails the test.

The [SDK example](https://github.com/Relayna/relayna-cell/blob/cell-v0.2.0/examples/agents-sdk/README.md) is a **uv-managed Python 3.13 project** with `pyproject.toml` and a committed `uv.lock`. For local development on Linux or macOS, [install uv](https://docs.astral.sh/uv/getting-started/installation/) and run:

```bash
cd examples/agents-sdk
uv sync --locked
uv run --locked agent.py --help
cd ../..
```

This checks the local SDK installation. Use `make model-smoke` from the repository root on macOS for the sandboxed agent test above. Container builds install the locked environment with uv; agents use that preinstalled environment without downloading dependencies at runtime. Building the image does not require uv on the host.

Only `/v1/chat/completions` is exposed by the inference gateway; model-management endpoints are blocked. No inference ports are published to macOS or the LAN. The test discovers the gateway's current private address and grants that exact endpoint to a contained agent. Delegated tool Cells remain offline. A small trusted external SDK runner has access to the local Cell API socket; the sandboxed workload never receives it.

The test cleans up its Cells and external SDK runner, retaining process/output audit history. A summary is stored inside the VM at `/var/lib/relayna-cell/model-smoke-latest.json`. In Grafana, filter by a Cell ID printed by the test. Contained SDK events appear as workload output; runtime process and network records retain their separate trusted provenance. Delegated SDK orchestration prints to the test console, while its executed commands and output are journaled by Cell.

Inspect the model from **macOS**:

```bash
limactl shell relayna-cell sudo docker compose -f /opt/relayna-cell/deploy/inference/compose.yaml ps
limactl shell relayna-cell sudo docker compose -f /opt/relayna-cell/deploy/inference/compose.yaml exec -T ollama ollama list
```

Inside the **Linux VM**, use the same `sudo docker compose ...` commands without the `limactl shell relayna-cell` prefix. To stop inference from **macOS** while keeping its downloaded model:

```bash
limactl shell relayna-cell sudo docker compose -f /opt/relayna-cell/deploy/inference/compose.yaml stop
```

See [the SDK agent](https://github.com/Relayna/relayna-cell/blob/cell-v0.2.0/examples/agents-sdk/agent.py) and [inference deployment](https://github.com/Relayna/relayna-cell/blob/cell-v0.2.0/deploy/inference/compose.yaml). This small model is intended for integration and simple coding experiments; passing this test does not establish general coding reliability.
