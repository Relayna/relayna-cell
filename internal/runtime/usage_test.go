package runtime

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moby/moby/client"
)

func TestReadUsage(t *testing.T) {
	id := strings.Repeat("a", 64)
	for _, dir := range []string{"docker/" + id, "system.slice/docker-" + id + ".scope", "machine.slice/libpod-" + id + ".scope"} {
		t.Run(dir, func(t *testing.T) {
			base := t.TempDir()
			path := filepath.Join(base, dir)
			if err := os.MkdirAll(path, 0700); err != nil {
				t.Fatal(err)
			}
			write := func(name, value string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(path, name), []byte(value), 0600); err != nil {
					t.Fatal(err)
				}
			}
			write("memory.current", "4096\n")
			write("cpu.stat", "user_usec 500\nusage_usec 1234\nsystem_usec 734\n")
			for _, suffix := range []string{"", "/container"} {
				got, err := readUsage(base, id, "1:name=test:/test\n0::/"+dir+suffix+"\n")
				if err != nil || got != (Usage{MemoryBytes: 4096, CPUUsageMicros: 1234}) {
					t.Fatalf("got %+v, %v", got, err)
				}
			}
			for _, bad := range []string{"0::/", "0::/a/../" + dir, "1:cpu:/" + dir, "0::/" + dir + "2", "0::/" + strings.Repeat("b", 64)} {
				if _, err := readUsage(base, id, bad); err == nil {
					t.Errorf("accepted %q", bad)
				}
			}
			pathInfo := "0::/" + dir
			if _, err := readUsage(base, id[:12], pathInfo); err == nil {
				t.Error("accepted shortened ID")
			}
			write("memory.current", "-1")
			if _, err := readUsage(base, id, pathInfo); err == nil {
				t.Error("accepted negative memory")
			}
			write("memory.current", "0")
			for _, bad := range []string{"user_usec 42", "usage_usec -1", "usage_usec abc"} {
				write("cpu.stat", bad)
				if _, err := readUsage(base, id, pathInfo); err == nil {
					t.Errorf("accepted %q", bad)
				}
			}
		})
	}
	if _, err := hostUsage(id, 0); err == nil {
		t.Error("accepted stopped container")
	}
}

func TestDockerUsageInspect(t *testing.T) {
	id := strings.Repeat("a", 64)
	for _, test := range []struct{ body, want string }{
		{`{"State":{"Running":false}}`, "container not running"},
		{`{"State":{"Running":true,"Pid":0}}`, "container has no host PID"},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" || !strings.HasSuffix(r.URL.Path, "/containers/"+id+"/json") {
				t.Errorf("inspect: %s %s", r.Method, r.URL)
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, test.body)
		}))
		defer server.Close()
		c, err := client.NewClientWithOpts(client.WithHost("tcp://"+server.Listener.Addr().String()), client.WithAPIVersion("1.56"))
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		if _, err := (&Docker{Client: c}).Usage(t.Context(), id); err == nil || err.Error() != test.want {
			t.Fatalf("expected %q, got %v", test.want, err)
		}
	}
}

func TestPodmanUsageInspect(t *testing.T) {
	dir := t.TempDir()
	id := strings.Repeat("b", 64)
	script := `#!/bin/sh
[ "$*" = "--remote=false inspect --type=container --format={{.State.Pid}} ` + id + `" ] || exit 2
echo 0
`
	if err := os.WriteFile(filepath.Join(dir, "podman"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	if _, err := (&Podman{}).Usage(t.Context(), id); err == nil || err.Error() != "container has no host PID" {
		t.Fatalf("unexpected result: %v", err)
	}
	if _, err := (&Podman{}).Usage(t.Context(), "other"); err == nil || !strings.Contains(err.Error(), "podman inspect") {
		t.Fatalf("expected inspect error, got %v", err)
	}
}
