package main

import (
	"bytes"
	"testing"

	"github.com/sarattha/relayna-cell/pkg/cell"
)

func TestVersionDoesNotReadTask(t *testing.T) {
	var out, diag bytes.Buffer
	code := run(t.Context(), []string{"--version"}, nil, &out, &diag)
	if code != 0 || out.String() != "cell-task "+cell.Version+"\n" || diag.Len() != 0 {
		t.Fatalf("version: %d, %q, %q", code, out.String(), diag.String())
	}
}
