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

## Find work

```sh
sudo cell list --state active --format table
sudo cell list --state failed --limit 25 --format table
sudo cell list --state failed --limit 25 --after LAST_CELL_ID --format table
```

`active` includes preparing and running Cells. Exact states are `preparing`, `running`, `exited`, `failed`, `interrupted` and `deleted`. The state describes the Cell lifecycle. A deleted Cell may have hosted a successful or failed task.

The default `cell list` still writes the full JSON array to stdout. Use `--format json` explicitly in scripts or `--format table` for the ID, state, name, image and UTC creation time. The table escapes control characters. Filtering and pagination require a server with list support. A client connected to an older server rejects filtered results so that it cannot accidentally present all Cells as active.

Pages run in ascending Cell ID order. Use `--limit` with 1–1000 and keep the same filter when continuing. If more rows exist, the CLI prints the next `--after` value on stderr. Scripts can use the last ID of a full page and stop on a short or empty page. This is a live view, so changes during pagination can affect which rows appear.

## Inspect one Cell

```sh
sudo cell inspect CELL_ID
sudo cell events --after 100 CELL_ID
sudo cell events --follow CELL_ID
sudo cell exec --timeout 30 CELL_ID -- python --version
```

`events` emits newline-delimited JSON. Its cursor is a numeric event sequence, independent of the ID cursor used by `list`. The execution command forwards stdout, stderr and the process exit status. A command timeout stops the Cell. Download required files before deletion or expiry.

If the connection fails, verify the service with `sudo systemctl status cell-server` on Linux. On macOS, check `limactl list` and run `./scripts/cell health` from the host.
