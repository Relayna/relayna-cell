# Relayna Cell architecture decisions

The [interactive architecture guide](architecture.html) shows the **macOS/Lima Docker deployment**. Open the HTML file locally for offline component and sequence diagrams. Native Linux also supports rootful Podman.

[![Logical architecture of the operator, Cell server, gVisor workloads, inference and audit services](assets/relayna-cell-architecture.png)](assets/relayna-cell-architecture.png)

*The diagram shows logical clients. The supplied workflows run on dedicated Linux hosts or an Apple Silicon Mac with a Linux VM. There is no native Windows sandbox.*

## Accepted product scope

The MVP supports external agents delegating shell/code operations and complete agents running inside a Cell. It audits process execution while enforcing network, filesystem, and resource restrictions. Local inference is shared and remains outside gVisor. The Linux installer and the Lima VM both include Grafana Alloy, Loki and Grafana.

A Cell owns the isolated environment and its lifetime. An API execution owns a submitted command, output stream, and exit status. Multiple executions share a Cell's workspace. Runtime process events carry container and process identities; an execution ID is attached only where the API actually knows it. We do not claim perfect causal attribution between arbitrary agent child processes and API calls.

## Implementation boundaries

| Component | Responsibility | Authority |
| --- | --- | --- |
| CLI, Go client and task launcher | Submit requests and read results through the local socket or, for the CLI and Go client, Lima SSH | Trusted local operator |
| Cell server | Admission, lifecycle, SQLite journal, workspace transfer | Root on the dedicated Linux host or VM with engine access |
| Docker or Podman adapter | Translate the Cell spec into a restricted runtime profile | Container and network administration |
| gVisor observer | Decode bounded SecCheck packets and report execution evidence | Root-only Unix socket outside workloads |
| Egress proxy | Enforce exact approved destinations and record decisions | Outbound connections from the VM |
| Workload and cell-init | Execute tools and access the bounded workspace | UID 65532 inside gVisor |
| Alloy | Tail trusted event envelopes and ship them to Loki | Read-only log mount; no Docker socket |
| Loki and Grafana | Store, query, and display log projections | Dedicated management network and persistent volumes |

The first deployment combines the API, node operations, observer, and proxy in one Go server process. Internal interfaces separate these responsibilities. This is a single-operator development deployment; separating privileged node operations from a remotely accessible control plane is required before adding remote tenants.

## Enforcement and failure semantics

Admission rejects unsupported configuration instead of passing arbitrary Docker options through the API. Workload specifications cannot select a different runtime, add host mounts, grant capabilities, expose ports, or set privileged mode. Image-declared volumes are rejected.

Offline Cells use `network=none`. Network-enabled Cells use a dedicated internal bridge whose host interface begins with `rc`. Host INPUT and forwarding rules restrict this interface to the egress proxy. IPv6 forwarding and host access are denied. Proxy environment variables support ordinary HTTP clients, while kernel rules enforce the boundary even when a workload ignores those variables.

Destination grants are immutable for a Cell lifetime. A private inference address must be explicitly approved. CONNECT authorizes a host/port connection; it does not inspect TLS payloads or restrict methods within that tunnel. Applications needing protocols other than HTTP or CONNECT are currently unsupported.

CPU and memory limits are applied through the engine and cgroups. The `pids` setting becomes a workload `RLIMIT_NPROC`; the host cgroup gets that limit plus 128 for gVisor runtime threads and helpers. Guest tasks and host threads are different resources, and applying a small guest limit directly to the host can prevent the sandbox from starting. Workspace/tmpfs, file-size, output, and lifetime limits constrain additional resource use. Limit behavior is checked against the pinned runtime. See [gVisor's resource model](https://gvisor.dev/docs/architecture_guide/resources/).

Tracing starts before the initial workload. The remote SecCheck stream is asynchronous. Dropped events and disconnected observers make auditing incomplete and trigger workload shutdown; they are not synchronous execution-denial decisions. Environment arrays are stripped at the receiver. Unknown trace message types are ignored for protocol compatibility; the configured trace profile is explicitly pinned and tested.

At process exit or deadline, the controller drains available output, records the result, revokes network access, and removes runtime resources. Cancellation of an API execution stops the whole Cell. Before accepting work after a server restart, reconciliation removes all resources with the Cell ownership label. Durable audit records survive cleanup.

## Audit and observability

An event has a stable event ID, monotonic journal sequence, timestamp, Cell ID, optional execution ID, source, kind, and payload. The source is assigned by the trusted producer, never extracted from workload text. SQLite commits precede JSONL export, so export failure leaves a recoverable journal entry and stops further admission.

Alloy reads exported segments, parses only the outer envelope, preserves event IDs as structured metadata, removes filename labels, and writes to Loki. Seven-day Loki retention is independent of Cell lifetime. Local journal exports have a fixed capacity. An optional server policy archives aged segments outside the Alloy directory after durably copying them. File positions and retries improve recovery but do not establish exactly-once ingestion. The replay utility exports the original records when Cell is stopped.

The [Grafana dashboards](dashboards.md) separate SDK task verdicts, API executions, lifecycle outcomes and inference decisions. Recent task and Cell links preserve the time range and open a filtered investigation. Whole-window counts deduplicate by event, Cell or execution ID. Interval charts and exit duration percentiles include replays. Loki coverage and retention can differ from the authoritative SQLite journal. The dashboards present historical evidence. Service lifecycle and failure records use the same journal. Infrastructure diagnostics remain in their bounded Docker/systemd logs.

## Operational limits and failure handling

The operator selects resource limits in the JSON specification. Values below apply to ordinary Cells. SDK profiles can impose tighter limits.

| Field | Default | Accepted range |
| --- | --- | --- |
| `cpu` | 1 | 0.1–4 CPUs |
| `memory_mib` | 256 | 64–2048 MiB |
| `workspace_mib` | 64 | 1 MiB to half of `memory_mib` |
| `pids` | 64 | 8–256 |
| `timeout_seconds` | 300 | 1–3600 seconds, including preparation |

When reducing memory below 128 MiB, lower `workspace_mib` too. The default workspace would exceed half the memory budget. At most eight Cells can be preparing or running at once.

- gVisor is required. There is no fallback to `runc` for Cells. Trusted observability services use ordinary containers outside the sandbox.
- Workloads run as UID/GID 65532 with all Linux capabilities dropped and `no-new-privileges`. Their root filesystem is read-only; `/workspace` and `/tmp` have explicit size limits. Images declaring extra Docker volumes are rejected.
- A Cell without explicit destinations or an SDK task inference grant has no external network. A Cell with approved destinations gets its own internal bridge. Host firewall rules block direct connections, other networks, and host services; only the egress proxy is reachable.
- The HTTP/CONNECT proxy matches exact host and port pairs, resolves and validates destinations, and dials the validated IP. Private destinations require `allow_private: true`; loopback, link-local, and multicast destinations remain blocked. HTTP redirects do not bypass destination checks.
- API executions are serialized within each Cell. Cancelling an execution, disconnecting its output stream, or exceeding its timeout stops the **whole Cell**, so detached descendants cannot continue unaudited.
- Streaming execution clients must keep reading responses. Each response write is limited to five seconds or the remaining execution deadline, whichever is shorter; cancellation and server shutdown interrupt blocked writes. Failure to deliver the final exit frame also stops the Cell.
- Process execution is audited, not synchronously approved. Shell built-ins and in-process language operations are not each represented as separate process executions. Network auditing covers proxy decisions and configured connection trace points; it is not a complete packet capture or HTTPS content inspection.
- Tracing is configured before startup. Detected trace drops, unexpected audit disconnects, workload log-stream failures, or journal write failures stop affected workloads. Output collection and process completion are monitored concurrently; an unexpected end of logs while a workload is active records an audit gap and stops that Cell. Detection is asynchronous. An operation can occur before the stop. Silent removal of a trace session remains a known monitoring gap.
- A server restart removes owned runtime resources and marks interrupted sessions. It does not resume workloads through a monitoring gap. Host administrators, the container engine, the VM kernel, and Cell services remain trusted.

## Follow-up work

Kubernetes, multi-tenant authorization, distributed storage, reconnectable sessions, GPU passthrough into Cells and program allowlisting are outside 0.2.0. The optional NVIDIA profiles serve inference outside the sandbox.

- Split privileged host operations from the control plane before remote or multi-tenant use.
- Add capability discovery, per-principal authorization, and a production secret-broker design.
- Add audit ingestion-lag and drop alerting and expand recovery tooling.
- Extend workload compatibility and benchmark monitoring overhead against representative agents.
- Add persistent workspace options.
- Implement Kubernetes as a backend, evaluating SIG Agent Sandbox for provisioning.

## Model and task integrations

The deterministic integration fixture verifies enforcement and protocol routing without a model download. A separate `make model-smoke` uses a local Ollama container, Qwen3 4B Instruct, and OpenAI Agents SDK for Python to test both execution modes with generated code and independent assertions. The framework integration remains outside the Go core: Cell does not depend on any agent framework.

In the Lima workflow, Ollama is shared infrastructure outside gVisor, with a persistent model volume and bounded CPU/memory. A separate gateway exposes only Chat Completions, so granting inference does not also grant Ollama's model-management APIs. The deployment publishes no host ports. The SDK's external runner is trusted and receives the local management socket; contained SDK agents have only the inference endpoint grant. OpenAI trace export and Ollama cloud features are disabled for this local test. Framework events are workload claims; SecCheck events remain the independent process evidence.

The SDK task launcher supports operator-selected profiles and bounded,
per-attempt artifact bundles. The server can archive older exports while
keeping all authoritative records in SQLite. See the
[task execution and evidence setup](evidence.md).

## References

- [gVisor runtime monitoring](https://gvisor.dev/docs/user_guide/runtimemonitor/)
- [Pinned SecCheck protocol](https://github.com/google/gvisor/tree/release-20261102.0/pkg/sentry/seccheck/sinks/remote)
- [Grafana Alloy file collection](https://grafana.com/docs/alloy/latest/reference/components/loki/loki.source.file/)
- [Loki structured metadata](https://grafana.com/docs/loki/latest/get-started/labels/structured-metadata/)
- [OpenAI Agents SDK model providers](https://developers.openai.com/api/docs/guides/agents/models)
- [Ollama OpenAI-compatible API](https://docs.ollama.com/api/openai-compatibility)
- [Ollama CPU container deployment](https://docs.ollama.com/docker)
