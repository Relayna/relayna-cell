package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sarattha/relayna-cell/pkg/cell"
)

func TestLocalFlagsSkipServerStartup(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "must-not-exist")
	for _, arg := range []string{"--version", "--help", "--invalid", "positional"} {
		var out, diag bytes.Buffer
		err := run([]string{"--data-dir", dir, "--run-dir", dir, arg}, &out, &diag)
		switch arg {
		case "--version":
			if err != nil || out.String() != "cell-server "+cell.Version+"\n" || diag.Len() != 0 {
				t.Errorf("version: %q, %q, %v", out.String(), diag.String(), err)
			}
		case "--help":
			if err != nil || !strings.Contains(diag.String(), "-version") {
				t.Errorf("help: %q, %v", diag.String(), err)
			}
		default:
			if err == nil {
				t.Errorf("accepted %s", arg)
			}
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatalf("unexpected startup with %s: %v", arg, err)
		}
	}
}
