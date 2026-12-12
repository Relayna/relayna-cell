package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"text/tabwriter"
	"time"

	"github.com/sarattha/relayna-cell/pkg/cell"
	"github.com/sarattha/relayna-cell/pkg/client"
)

const usage = `Usage: cell [--socket PATH | --lima VM] COMMAND [OPTIONS]

Manage sandboxed workloads
  create    Create a Cell from a JSON specification
  list      List Cells as JSON or a table, optionally filtered by state
  inspect   Show one Cell, including its configuration and status
  exec      Run a command in a session and return its exit code
  put       Upload a file to the workspace
  get       Write a workspace file to stdout
  events    Read or follow audit events as newline-delimited JSON
  delete    Stop a Cell and delete its workspace, retaining audit history

Check the installation
  health    Check server and journal health
  stats     Show server capacity or live resource usage for a running Cell
  version   Print the local CLI version
  help      Show help for a command

Examples
  cell create -f examples/session.json
  cell list --state active --format table
  cell exec CELL_ID -- python --version
  cell events --follow CELL_ID

Run "cell help COMMAND" for options. Place options before positional arguments.
`

var commands = map[string]string{
	"stats":   "stats [CELL_ID]",
	"health":  "health",
	"list":    "list [--state STATE] [--limit N] [--after CELL_ID] [--format json|table]",
	"create":  "create -f SPEC.json",
	"inspect": "inspect CELL_ID",
	"exec":    "exec [--timeout SECONDS] CELL_ID -- COMMAND [ARGS...]",
	"put":     "put CELL_ID LOCAL_FILE WORKSPACE_PATH",
	"get":     "get CELL_ID WORKSPACE_PATH > LOCAL_FILE",
	"events":  "events [--after SEQUENCE] [--follow] [CELL_ID]",
	"delete":  "delete CELL_ID",
	"version": "version",
	"proxy":   "proxy",
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	code, err := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	cancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(code)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) (int, error) {
	global := flag.NewFlagSet("cell", flag.ContinueOnError)
	global.SetOutput(io.Discard)
	socket := global.String("socket", "/run/relayna-cell/api.sock", "server socket")
	vm := global.String("lima", "", "connect to a Lima VM over SSH stdio")
	version := global.Bool("version", false, "print CLI version")
	err := global.Parse(args)
	help := global.NArg() == 0 || (global.NArg() == 1 && global.Arg(0) == "help")
	if err == flag.ErrHelp || (err == nil && !*version && help) {
		fmt.Fprintln(stdout, usage+"\nGlobal options")
		global.SetOutput(stdout)
		global.PrintDefaults()
		return 0, nil
	}
	if err != nil {
		return 1, fmt.Errorf("%w (see cell --help)", err)
	}
	args = global.Args()
	if *version {
		if len(args) != 0 {
			return 1, errors.New("use cell --version without a command")
		}
		args = []string{"version"}
	}
	if args[0] == "help" {
		if len(args) != 2 {
			return 1, errors.New("usage: cell help [COMMAND]")
		}
		args = []string{args[1], "--help"}
	}

	command := args[0]
	syntax, ok := commands[command]
	if !ok {
		return 1, fmt.Errorf("unknown command %q (see cell --help)", command)
	}
	f := flag.NewFlagSet(command, flag.ContinueOnError)
	f.SetOutput(io.Discard)
	var spec, state, cursor, format string
	var timeout, limit int
	var after int64
	var follow bool
	switch command {
	case "list":
		f.StringVar(&state, "state", "", "active (preparing or running), preparing, running, exited, deleted, failed or interrupted")
		f.IntVar(&limit, "limit", 0, "page size, 1–1000 (omit for all matching Cells)")
		f.StringVar(&cursor, "after", "", "start after the last Cell ID on the previous page")
		f.StringVar(&format, "format", "json", "output format, json or table")
	case "create":
		f.StringVar(&spec, "f", "", "path to a JSON Cell specification")
	case "exec":
		f.IntVar(&timeout, "timeout", 60, "seconds, 1–300 (expiration stops the Cell)")
	case "events":
		f.BoolVar(&follow, "follow", false, "follow events until interrupted")
		f.Int64Var(&after, "after", 0, "return events after this sequence number")
	}
	if err := f.Parse(args[1:]); err == flag.ErrHelp {
		fmt.Fprintln(stdout, "Usage: cell "+syntax)
		f.SetOutput(stdout)
		f.PrintDefaults()
		return 0, nil
	} else if err != nil {
		return 1, fmt.Errorf("%w (see cell help %s)", err, command)
	}
	args = f.Args()
	invalid := fmt.Errorf("usage: cell %s", syntax)
	switch command {
	case "exec":
		if len(args) < 2 || timeout < 1 || timeout > 300 {
			return 1, invalid
		}
	case "stats":
		if len(args) > 1 {
			return 1, invalid
		}
	case "events":
		if len(args) > 1 || after < 0 {
			return 1, invalid
		}
	case "inspect", "delete":
		if len(args) != 1 {
			return 1, invalid
		}
	case "put":
		if len(args) != 3 {
			return 1, invalid
		}
	case "get":
		if len(args) != 2 {
			return 1, invalid
		}
	default:
		if len(args) != 0 {
			return 1, invalid
		}
	}
	if command == "version" {
		_, err := fmt.Fprintln(stdout, "cell "+cell.Version)
		return 0, err
	}
	if command == "proxy" {
		conn, err := net.Dial("unix", *socket)
		if err != nil {
			return 1, err
		}
		defer conn.Close()
		go func() { io.Copy(conn, os.Stdin); conn.(*net.UnixConn).CloseWrite() }()
		_, err = io.Copy(stdout, conn)
		return 0, err
	}
	c := client.New(*socket)
	if *vm != "" {
		c, err = client.NewLima(*vm)
		if err != nil {
			return 1, err
		}
	}
	defer c.HTTP.CloseIdleConnections()
	copyResponse := func(method, path string, body io.Reader) error {
		r, e := c.Request(ctx, method, path, body)
		if e != nil {
			return e
		}
		defer r.Body.Close()
		_, e = io.Copy(stdout, r.Body)
		return e
	}
	switch command {
	case "stats":
		if len(args) == 1 {
			return 0, copyResponse("GET", "/v1alpha1/cells/"+url.PathEscape(args[0])+"/stats", nil)
		}
		return 0, copyResponse("GET", "/v1alpha1/stats", nil)
	case "health":
		return 0, copyResponse("GET", "/healthz", nil)
	case "list":
		params := url.Values{}
		f.Visit(func(option *flag.Flag) {
			if option.Name != "format" {
				params.Set(option.Name, option.Value.String())
			}
		})
		if params.Has("limit") && limit == 0 {
			return 1, fmt.Errorf("--limit must be between 1 and %d", cell.MaxListLimit)
		}
		if (state == "" && params.Has("state")) || (cursor == "" && params.Has("after")) {
			return 1, errors.New("--state and --after require non-empty values when provided")
		}
		options := cell.ListOptions{State: state, Limit: limit, After: cursor}
		if err := options.Validate(); err != nil {
			return 1, fmt.Errorf("%w (see cell help list)", err)
		}
		return 0, listCells(ctx, c, params, format, stdout, stderr)
	case "create":
		if spec == "" {
			return 1, invalid
		}
		b, e := os.Open(spec)
		if e != nil {
			return 1, e
		}
		defer b.Close()
		return 0, copyResponse("POST", "/v1alpha1/cells", b)
	case "inspect", "delete":
		method := "GET"
		if command == "delete" {
			method = "DELETE"
		}
		return 0, copyResponse(method, "/v1alpha1/cells/"+url.PathEscape(args[0]), nil)
	case "exec":
		cmd := args[1:]
		if cmd[0] == "--" {
			cmd = cmd[1:]
		}
		if len(cmd) == 0 {
			return 1, invalid
		}
		code := 0
		e := c.Exec(ctx, args[0], cell.ExecRequest{Command: cmd, TimeoutSeconds: timeout}, func(frame cell.Frame) error {
			var e error
			if frame.Stream == "stdout" {
				_, e = stdout.Write(frame.Data)
			}
			if frame.Stream == "stderr" {
				_, e = stderr.Write(frame.Data)
			}
			if frame.ExitCode != nil {
				code = *frame.ExitCode
			}
			return e
		})
		return code, e
	case "put":
		b, e := os.Open(args[1])
		if e != nil {
			return 1, e
		}
		defer b.Close()
		return 0, copyResponse("PUT", "/v1alpha1/cells/"+url.PathEscape(args[0])+"/files?path="+url.QueryEscape(args[2]), b)
	case "get":
		return 0, copyResponse("GET", "/v1alpha1/cells/"+url.PathEscape(args[0])+"/files?path="+url.QueryEscape(args[1]), nil)
	case "events":
		enc := json.NewEncoder(stdout)
		for {
			events, e := c.Events(ctx, f.Arg(0), after)
			if e != nil {
				return 1, e
			}
			for _, event := range events {
				if e = enc.Encode(event); e != nil {
					return 1, e
				}
				after = event.Sequence
			}
			if len(events) == 1000 {
				continue
			}
			if !follow {
				return 0, nil
			}
			select {
			case <-ctx.Done():
				return 0, nil
			case <-time.After(time.Second):
			}
		}
	default:
		return 1, invalid
	}
}

func listCells(ctx context.Context, c *client.Client, params url.Values, format string, stdout, stderr io.Writer) error {
	if format != "json" && format != "table" {
		return errors.New("--format must be json or table")
	}
	path := "/v1alpha1/cells"
	if len(params) > 0 {
		path += "?" + params.Encode()
	}
	r, err := c.Request(ctx, "GET", path, nil)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if len(params) > 0 && r.Header.Get("X-Cell-List-Version") != "1" {
		return errors.New("server does not support filtered listing, upgrade cell-server or run cell list without filters")
	}
	if format == "json" {
		_, err = io.Copy(stdout, r.Body)
	} else {
		var cells []cell.Cell
		if err := json.NewDecoder(r.Body).Decode(&cells); err != nil {
			return err
		}
		if len(cells) == 0 {
			_, err = fmt.Fprintln(stdout, "No matching Cells.")
			return err
		}
		w := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "CELL ID\tSTATE\tNAME\tIMAGE\tCREATED (UTC)")
		for _, item := range cells {
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", item.ID, item.State,
				tableText(item.Spec.Name), tableText(item.Spec.Image), item.CreatedAt.UTC().Format(time.RFC3339))
		}
		err = w.Flush()
	}
	if next := r.Header.Get("X-Next-Cursor"); err == nil && next != "" {
		_, err = fmt.Fprintf(stderr, "Next page: repeat with --after %s\n", next)
	}
	return err
}

// Keep terminal control characters and tabs in data out of the table layout.
func tableText(s string) string {
	if s == "" {
		return "—"
	}
	q := strconv.Quote(s)
	return q[1 : len(q)-1]
}
