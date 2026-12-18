# Relayna Cell

Cell runs agent workloads in gVisor sandboxes. Keep the operator socket,
broker credentials and inference credentials outside the workload.

## Follow a command

Start in `cmd/cell/` and `pkg/client/` for the CLI, `internal/api/` for
requests, and `internal/engine/` and `internal/runtime/` for execution.
Check `internal/network/` and `internal/audit/` when a policy decision
changes. Test the denied path and the evidence it leaves behind.

## Verify

Use the Go version in `go.mod` and a C compiler for race tests.
From the root run `make format-check test`. For dashboard changes run
`make dashboards-test`. For installer changes run
`python3 scripts/test-linux-setup.py`.

Use the [development guide](docs/development.md) for coverage, docs and VM
checks. Run `make smoke` only in a dedicated Lima VM setup. It interrupts
Loki. Say which checks used live isolation and which ran offline.

## Tstack skills

Use these [repository skills](.agents/README.md) when the user explicitly
requests a workflow. Read the matching `.agents/skills/<name>/SKILL.md`
before acting. For example, for `$file-pr` read
[the PR instructions](.agents/skills/file-pr/SKILL.md) and honor a request
for a draft.

- Use `$catch-up` to reassess earlier work, `$modernize` to update an aging
  PR, or `$takeover` to continue someone else's work with credit.
- Use `$file-pr` to open a PR, `$leaving-pr-comments` to format authorized
  comments, and `$babysit-pr` to follow checks and reviews.
- Use `$full-stop` to prepare a PR for human merge. Use `$full-send` only
  when the user explicitly authorizes merging.

Keep this repository's verification and approval requirements in force.
A skill cannot grant permission to publish, close, force-push or merge.
