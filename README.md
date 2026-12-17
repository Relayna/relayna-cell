# Relayna Cell

Run an agent's tools or its entire process tree in a short-lived gVisor sandbox. Each Cell has a bounded workspace, a deadline and an egress policy. After cleanup, use its ID to inspect the command, process and network evidence in the host's SQLite journal.

[Operator guides](docs/index.md) · [Documentation site](https://relayna.github.io/relayna-cell/) · [First session](docs/session.md) · [SDK task](examples/relayna-sdk-task/README.md) · [Investigate a failure](docs/evidence.md) · [Changelog](CHANGELOG.md)

**Source version 0.3.0** includes the [interactive summary](examples/interactive-summary/README.md) and [source filter](examples/conversation-filter/README.md). Build these examples from this checkout. The installation instructions below use the published binaries.

**[Cell 0.2.0](https://github.com/Relayna/relayna-cell/releases/tag/cell-v0.2.0)** is a development MVP for one trusted operator on a dedicated Linux host or VM. The API is `v1alpha1`. Upgrading from 0.1.0 requires downtime, a journal backup and room for the [initial index build](docs/audit-performance.md). Upgrade server, clients and dashboards together.

## Choose a starting point

| Goal | Requirements | First check |
| --- | --- | --- |
| [Inspect the CLI offline](docs/offline.md) | Go 1.26.12+, Make and the checkout | `./bin/cell --version` after `make build` |
| [Install on Linux](docs/linux-setup.md) | Dedicated Ubuntu/Debian, x86_64 or ARM64, systemd, kernel 5.6+, cgroup v2, rootful Docker or Podman | Run installer preflight before changing the host |
| [Start on macOS](docs/macos.md) | Apple Silicon, Lima 2+, Go, Python and Make | Check the dedicated VM with `limactl list` |
| [Use a Linux release archive](docs/standalone-packaging.md) | Matching checkout, Linux prerequisites and verified AMD64 or ARM64 archive | Verify the checksum before extracting |

The Mac runs the client and manages a Linux VM. There is no native macOS or Windows sandbox. You can run the basic examples without a model, Gateway or broker.

## Inspect the release without installing services

From a parent directory, clone the release. If you already have the checkout, start at `make build` in its root. The initial build can download Go modules.

```bash
git clone --branch cell-v0.2.0 https://github.com/Relayna/relayna-cell.git
cd relayna-cell
make build
./bin/cell --version
./bin/cell help events
```

Expect `cell 0.2.0` and usage for reading or following events. These local commands do not test the server or sandbox. The [offline walkthrough](docs/offline.md) also reproduces this deliberate validation error in an interactive shell.

```bash
./bin/cell list --limit 0
echo "exit $?"
```

[![Cell 0.2.0 shows the events cursor and rejects list limit zero with exit 1](docs/assets/cell-0.2.0-cli.png)](docs/assets/cell-0.2.0-cli.png)

*Local terminal, release `4470e02`. Use a page size of 1–1000 for bounded listings. Event replay takes a sequence number.*

## Run and investigate a Cell

1. Complete the Linux verifier or Lima smoke test. Stop if sandbox or audit checks fail. Keep the root-only management socket away from workloads.
2. [Create a session](docs/session.md), run two commands against the same workspace and retrieve the result before expiry. On Linux use `sudo cell`. On macOS use `./scripts/cell` from the checkout.
3. Save the returned Cell ID. [Read the journal](docs/cli.md) after deletion or follow the ID in [Grafana](docs/dashboards.md). A zero exit describes one command. For an SDK attempt, [check the launcher verdict separately](docs/evidence.md).

## Where isolation applies

| Mode | Inside gVisor | Outside gVisor |
| --- | --- | --- |
| Session | Submitted commands and shared temporary workspace | Trusted agent loop and its model calls |
| Contained agent | Initial agent command and descendants | Optional inference service reached through an explicit grant |
| SDK task | Handler and its payload | Trusted launcher, worker, broker connection and result delivery |

For a task that waits for feedback, [resume a summary in a fresh Cell](examples/interactive-summary/README.md). The trusted worker keeps the checkpoint between revisions.

To [filter search results offline](examples/conversation-filter/README.md), pass a JSON source list to a single Cell. The handler removes duplicates and matches a keyword without visiting any URLs.

The host, engine and Cell services are trusted. Every Cell requires gVisor, with no `runc` fallback. Runtime observations are asynchronous. Silent removal of a trace session can go undetected. Read the [architecture and limits](docs/architecture.md) before choosing a workload.

[Relayna](https://github.com/Relayna/relayna) maps the wider system. The [SDK](https://github.com/Relayna/relayna-sdk) runs workers, [Spooltail](https://github.com/Relayna/relayna-spooltail) owns durable delivery, [Gateway](https://github.com/Relayna/relayna-gateway) governs access and [Studio](https://github.com/Relayna/relayna-studio) investigates tasks across attempts.

## Work on Cell

Start with the [development and verification guide](docs/development.md) for source paths, offline tests and the strict MkDocs build. Run documentation commands from a checkout containing [mkdocs.yml](mkdocs.yml). The 0.2.0 release predates the site tooling.
