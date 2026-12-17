# Relayna Cell

A Cell is a disposable gVisor sandbox. Submit commands to a session, start a contained agent, or let a trusted launcher run one SDK task. Your durable handle is the **Cell ID**. Keep it when the workspace goes away.

## Source version 0.3.0

Use the [summary supervisor](https://github.com/Relayna/relayna-cell/tree/main/examples/interactive-summary) to resume a task after feedback, or the [source filter](https://github.com/Relayna/relayna-cell/tree/main/examples/conversation-filter) for a single offline transformation. Keep broker credentials, checkpoints and the operator socket on the trusted host. A waiting task can release its sandbox and start a new attempt when input arrives.

## Published installation examples

These guides cover [Cell 0.2.0](https://github.com/Relayna/relayna-cell/releases/tag/cell-v0.2.0) at [4470e02](https://github.com/Relayna/relayna-cell/commit/4470e02a7056d8b9a0298e37e4a7b99d69be1cf1), with management API `v1alpha1`. The documentation site was added after the tag. The workflows use released runtime behavior.

## Start with your machine

- **No sandbox host available?** [Check the CLI locally](offline.md) and [diagnose a synthetic failed attempt](offline.md#read-a-failed-attempt). No services or credentials are needed.
- **Dedicated Linux machine?** [Check prerequisites and install](linux-setup.md) with rootful Docker or Podman. You can also [verify prebuilt binaries](standalone-packaging.md).
- **Apple Silicon Mac?** [Provision the Lima VM](macos.md). Run the wrapper on the Mac. Sandbox execution takes place inside Linux.
- **Existing installation?** Before upgrading, [back up the journal and budget for indexing](audit-performance.md). A server restart interrupts active work.

## Follow one attempt

| Question | Where to look |
| --- | --- |
| Can the operator admit work? | [Health, active slots and export capacity](cli.md#check-capacity-and-live-usage) |
| How do I get a file out before cleanup? | [Session walkthrough](session.md) |
| Did a handler return valid JSON? | [SDK launcher and task verdict](evidence.md) |
| Which commands ran or destinations were denied? | [Journal events](evidence.md#inspect-the-journal) and [Grafana investigation](dashboards.md) |
| Which operations can I trust? | [Architecture and monitoring gaps](architecture.md) |

Cell assumes **one trusted operator**. Keep the management socket, engine, journal and credentials on the trusted host. A sandbox's stdout can contain arbitrary claims. Read the outer event's source and kind before interpreting it.

## Find the owning project

[Relayna](https://github.com/Relayna/relayna) connects the components. Use [SDK](https://github.com/Relayna/relayna-sdk) for worker integration, [Spooltail](https://github.com/Relayna/relayna-spooltail) for lease and replay semantics, [Gateway](https://github.com/Relayna/relayna-gateway) for governed inference, and [Studio](https://github.com/Relayna/relayna-studio) for the wider task history. See [Examples](https://github.com/Relayna/relayna-examples) for integrated flows and [Deploy](https://github.com/Relayna/relayna-deploy) for stack profiles.

For local builds, regression tests and the source map, see [development and verification](development.md).
