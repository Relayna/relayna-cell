package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
