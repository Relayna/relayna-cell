package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/sarattha/relayna-cell/pkg/cell"
)

func runCLI(t *testing.T, args ...string) (int, string, string, error) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code, err := run(t.Context(), append([]string{"--socket", "test.sock"}, args...), &stdout, &stderr)
	return code, stdout.String(), stderr.String(), err
}

// A short relative name stays inside the Unix socket path limit on macOS.
func serveCLI(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	t.Chdir(t.TempDir())
	l, err := net.Listen("unix", "test.sock")
	if err != nil {
		t.Fatal(err)
	}
	s := &http.Server{Handler: handler}
	done := make(chan error, 1)
	go func() { done <- s.Serve(l) }()
	t.Cleanup(func() {
		if err := s.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
		if err := <-done; err != http.ErrServerClosed {
			t.Error(err)
		}
	})
}

func TestHelpAndVersionAreOffline(t *testing.T) {
	var calls atomic.Int32
	serveCLI(t, func(http.ResponseWriter, *http.Request) { calls.Add(1) })
	for _, args := range [][]string{{}, {"-h"}, {"--help"}, {"help"}} {
		code, out, diag, err := runCLI(t, args...)
		if err != nil || code != 0 || diag != "" || !strings.Contains(out, "cell create -f") || !strings.Contains(out, "--lima") {
			t.Errorf("%v: %d %q %q %v", args, code, out, diag, err)
		}
	}
	for cmd, syntax := range commands {
		for _, args := range [][]string{{cmd, "--help"}, {"help", cmd}, {cmd, "-h"}} {
			code, out, diag, err := runCLI(t, args...)
			if err != nil || code != 0 || diag != "" || !strings.Contains(out, "Usage: cell "+syntax) {
				t.Errorf("%v: %d %q %q %v", args, code, out, diag, err)
			}
		}
	}
	for _, arg := range []string{"--version", "version"} {
		code, out, diag, err := runCLI(t, arg)
		if err != nil || code != 0 || diag != "" || out != "cell "+cell.Version+"\n" {
			t.Fatal(arg, out, err)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("help contacted API %d times", calls.Load())
	}
}

func TestInvalidArgumentsAreRejectedBeforeRequests(t *testing.T) {
	var calls atomic.Int32
	serveCLI(t, func(http.ResponseWriter, *http.Request) { calls.Add(1) })
	for _, args := range [][]string{
		{"--unknown"}, {"--version", "delete"}, {"help", "typo"}, {"help", "get", "bad"},
		{"list", "extra"}, {"list", "--limit", "-1"}, {"list", "--limit", "0"}, {"list", "--limit", "1001"},
		{"list", "--format", "csv"}, {"list", "--state", "unknown"}, {"list", "--state="}, {"list", "--after="}, {"list", "--after", "bad id"},
		{"create"}, {"create", "-f", "file", "extra"}, {"delete"}, {"delete", "bad", "extra"}, {"inspect", "--x"},
		{"health", "unexpected"}, {"put", "id"}, {"get"}, {"exec", "id", "--"}, {"exec", "--timeout", "301", "id", "true"},
		{"events", "id", "--follow"}, {"events", "--after", "-1"}, {"events", "a", "b"},
	} {
		if _, out, _, err := runCLI(t, args...); err == nil || out != "" {
			t.Errorf("expected rejection for %v, got %q, %v", args, out, err)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("unexpected requests: %d", calls.Load())
	}
}

func TestListCompatibilityAndPagination(t *testing.T) {
	const response = `[{"id":"abc","state":"running","spec":{"name":"bad\nname\t\u001b[31m","image":"test"},"created_at":"2026-11-01T07:00:00+07:00","extra":true}]`
	serveCLI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1alpha1/cells" || r.Method != "GET" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		switch r.URL.RawQuery {
		case "": // Old servers provide no capability header.
		case "state=active": // They also ignore filters.
		case "limit=1&state=active":
			w.Header().Set("X-Cell-List-Version", "1")
			w.Header().Set("X-Next-Cursor", "abc")
		case "after=abc&limit=1&state=active":
			w.Header().Set("X-Cell-List-Version", "1")
			fmt.Fprint(w, "[]")
			return
		default:
			t.Errorf("unexpected query %s", r.URL.RawQuery)
		}
		fmt.Fprint(w, response)
	})
	for _, args := range [][]string{{"list"}, {"list", "--format", "json"}} {
		if code, out, diag, err := runCLI(t, args...); err != nil || code != 0 || diag != "" || out != response {
			t.Errorf("JSON changed: %q %q %v", out, diag, err)
		}
	}
	if _, out, _, err := runCLI(t, "list", "--state", "active"); err == nil || !strings.Contains(err.Error(), "upgrade") || out != "" {
		t.Fatal(out, err)
	}
	for _, format := range []string{"table", "json"} {
		args := []string{"list", "--state", "active", "--format", format, "--limit", "1"}
		code, out, diag, err := runCLI(t, args...)
		if err != nil || code != 0 || !strings.Contains(diag, "--after abc") {
			t.Fatal(out, diag, err)
		}
		if format == "json" && out != response {
			t.Fatal(out)
		}
		if format == "table" && (!strings.Contains(out, "CELL ID") || !strings.Contains(out, "2026-11-01T00:00:00Z") || !strings.Contains(out, `bad\nname\t\x1b`) || strings.Count(out, "\n") != 2) {
			t.Fatal(out)
		}
		code, out, diag, err = runCLI(t, append(args, "--after", "abc")...)
		if err != nil || code != 0 || diag != "" || (format == "table" && out != "No matching Cells.\n") || (format == "json" && out != "[]") {
			t.Fatal(out, diag, err)
		}
	}
}

func TestOperatorCommands(t *testing.T) {
	type call struct {
		args                           []string
		method, uri, body, reply, want string
	}
	for _, tc := range []call{
		{[]string{"stats"}, "GET", "/v1alpha1/stats", "", "capacity", "capacity"},
		{[]string{"stats", "X"}, "GET", "/v1alpha1/cells/X/stats", "", "usage", "usage"},
		{[]string{"health"}, "GET", "/healthz", "", `{"status":"ok"}`, `{"status":"ok"}`},
		{[]string{"create", "-f", "input"}, "POST", "/v1alpha1/cells", `{"image":"test"}`, `{"id":"x"}`, `{"id":"x"}`},
		{[]string{"inspect", "x"}, "GET", "/v1alpha1/cells/x", "", "details", "details"},
		{[]string{"delete", "x"}, "DELETE", "/v1alpha1/cells/x", "", "removed", "removed"},
		{[]string{"put", "x", "input", "a b"}, "PUT", "/v1alpha1/cells/x/files?path=a+b", "file contents", "saved", "saved"},
		{[]string{"get", "x", "a/b"}, "GET", "/v1alpha1/cells/x/files?path=a%2Fb", "", "binary\x00data", "binary\x00data"},
		{[]string{"events", "--after", "5", "x"}, "GET", "/v1alpha1/events?cell_id=x&after=5", "", "[]", ""},
	} {
		t.Run(tc.args[0], func(t *testing.T) {
			var called atomic.Bool
			serveCLI(t, func(w http.ResponseWriter, r *http.Request) {
				b, err := io.ReadAll(r.Body)
				if err != nil || r.Method != tc.method || r.RequestURI != tc.uri || string(b) != tc.body {
					t.Errorf("got %s %s %q (%v)", r.Method, r.RequestURI, b, err)
				}
				called.Store(true)
				fmt.Fprint(w, tc.reply)
			})
			if err := os.WriteFile("input", []byte(tc.body), 0600); err != nil {
				t.Fatal(err)
			}
			code, out, diag, err := runCLI(t, tc.args...)
			if !called.Load() || code != 0 || err != nil || out != tc.want || diag != "" {
				t.Fatal(out, diag, err)
			}
		})
	}
}

func TestExecPassesThroughCommandFlagsAndStatus(t *testing.T) {
	serveCLI(t, func(w http.ResponseWriter, r *http.Request) {
		var req cell.ExecRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.Join(req.Command, " ") != "tool --help" || req.TimeoutSeconds != 9 {
			t.Errorf("request %+v: %v", req, err)
		}
		fmt.Fprintln(w, `{"stream":"stdout","data":"b3V0"}
{"stream":"stderr","data":"ZXJy"}
{"stream":"exit","exit_code":17}`)
	})
	code, out, diag, err := runCLI(t, "exec", "--timeout", "9", "abc", "--", "tool", "--help")
	if code != 17 || err != nil || out != "out" || diag != "err" {
		t.Fatal(code, out, diag, err)
	}
}
