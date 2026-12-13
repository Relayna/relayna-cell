# Run a session and keep the result

Use a session when a trusted caller needs to run several commands in the same workspace. This example uses `examples/session.json` with `python:3.13-slim`, no external network grant and a five-minute lifetime including preparation. The trusted engine may pull the image before startup.

## Check your target

Complete [Linux verification](linux-setup.md#completion-checks-and-access) or the [Lima smoke test](macos.md) first. Use Bash and `jq` from the **checkout root**, in the same terminal throughout. Choose **one** command array so every step addresses the same server.

On native Linux, as an authorized operator with sudo access:

```bash
operator=(sudo cell)
```

On the Mac, outside the Lima guest:

```bash
operator=(./scripts/cell)
```

Check the version, service and capacity before creating anything.

```bash
"${operator[@]}" --version
"${operator[@]}" health
"${operator[@]}" stats
"${operator[@]}" list --state active --limit 25 --format table
```

Expect `cell 0.2.0`, health `status` of `ok` with `api_version` of `v1alpha1`, and `journal.healthy` set to true. An empty table prints `No matching Cells.` If all eight slots are in use, wait. If the journal is unhealthy or near its export limit, [inspect storage](cli.md#check-capacity-and-live-usage) before submitting work.

## Save the Cell ID

```bash
session=$("${operator[@]}" create -f examples/session.json)
printf '%s\n' "$session"
cell_id=$(jq -er 'select(.state == "running") | .id' <<<"$session")
```

Continue only after a successful create with a nonempty `cell_id`. Check `expires_at` in the response. If the response is lost, inspect the active list and journal before retrying. An ID in a preparation error is useful for investigation. Never delete a Cell based solely on an error message.

## Transfer a file across the boundary

Make a private scratch directory on the operator machine. Stop if `mktemp` fails. The first command inside the Cell uppercases the input. The second reads the output from the same workspace.

```bash
work=$(mktemp -d)
```

Use it for the local input and output. Run one command at a time and stop on any error.

```bash
printf 'hello\n' > "$work/input.txt"
"${operator[@]}" put "$cell_id" "$work/input.txt" input.txt
"${operator[@]}" exec --timeout 30 "$cell_id" -- sh -c \
  'tr a-z A-Z < /workspace/input.txt > /workspace/result.txt'
"${operator[@]}" exec "$cell_id" -- cat /workspace/result.txt
"${operator[@]}" get "$cell_id" result.txt > "$work/result.txt"
cat "$work/result.txt"
```

Expect `HELLO` twice. `put` and `get` take paths relative to `/workspace` inside the Cell. The shell redirects `get` on the operator machine. Check its exit status before trusting the file. A failed download can leave an empty or partial file.

Uploads, downloads, execution input and combined execution output are each limited to 4 MiB per operation. Only one API execution may run at a time in the Cell. Cancellation, timeout or failed output delivery can stop the **whole Cell**. If a step fails, check `inspect` and `events` before continuing. Retrieve needed files while the Cell is still running.

## Delete the session and inspect history

After confirming the downloaded file, check the ID and name (`tool-session`) before deleting the workspace. Keep the ID and the local result.

```bash
"${operator[@]}" inspect "$cell_id"
```

```bash
"${operator[@]}" delete "$cell_id"
"${operator[@]}" events "$cell_id" |
  jq -c '[.sequence, .source, .event_kind, .execution_id]'
```

Deletion returns `{"status":"deleted"}`. Look for `cell.prepared`, command requests and exits, runtime process evidence and `cell.deleted`. File transfers can add helper executions. The journal survives deletion. If cleanup fails or `audit.gap` appears, preserve the ID and investigate before running more work. See [how to interpret the evidence](evidence.md#inspect-the-journal).

## Run the agent as the workload

For a short-lived job, `examples/agent.json` runs Python as the initial command. It starts a shell and prints a tool result. It needs no inference service. Use the same operator array and repository root.

```bash
agent=$("${operator[@]}" create -f examples/agent.json)
agent_id=$(jq -er '.id' <<<"$agent")
"${operator[@]}" inspect "$agent_id"
"${operator[@]}" events "$agent_id"
```

The command may still be running. Repeat the last two reads until `state` is `exited` and `exit_code` is zero, or investigate any failure. Look for `Agent running inside Cell` and `tool-result` in workload output. Runtime cleanup follows completion automatically. Use a session if you need to retrieve files before exit.

For the trusted external caller, run `python3 examples/external-agent.py` from the Mac checkout with Lima running. The Go client uses `client.NewLima("relayna-cell")` on macOS or `client.New("/run/relayna-cell/api.sock")` on Linux. Anything the caller runs outside Cell remains outside the sandbox.
