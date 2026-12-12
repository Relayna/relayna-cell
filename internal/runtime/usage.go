package runtime

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/moby/moby/client"
)

// Usage is a point-in-time sample of the host cgroup, including gVisor.
type Usage struct {
	CPUUsageMicros uint64 `json:"cpu_usage_usec"`
	MemoryBytes    uint64 `json:"memory_bytes"`
}

func (d *Docker) Usage(ctx context.Context, id string) (Usage, error) {
	r, err := d.Client.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if err != nil {
		return Usage{}, err
	}
	if r.Container.State == nil || !r.Container.State.Running {
		return Usage{}, fmt.Errorf("container not running")
	}
	return hostUsage(id, r.Container.State.Pid)
}

func (p *Podman) Usage(ctx context.Context, id string) (Usage, error) {
	b, err := podmanOutput(ctx, "inspect", "--type=container", "--format={{.State.Pid}}", id)
	if err != nil {
		return Usage{}, err
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		return Usage{}, err
	}
	return hostUsage(id, pid)
}

var fullID = regexp.MustCompile("^[a-f0-9]{64}$")

func hostUsage(id string, pid int) (Usage, error) {
	if pid <= 0 {
		return Usage{}, fmt.Errorf("container has no host PID")
	}
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/cgroup", pid))
	if err != nil {
		return Usage{}, err
	}
	return readUsage("/sys/fs/cgroup", id, string(raw))
}

// Only use a cgroup identified by the full container ID. A stale PID,
// custom layout or missing controller must never produce host-wide totals.
func readUsage(base, id, membership string) (Usage, error) {
	if !fullID.MatchString(id) {
		return Usage{}, fmt.Errorf("invalid container ID")
	}
	var group string
	for line := range strings.SplitSeq(membership, "\n") {
		if rel, ok := strings.CutPrefix(line, "0::/"); ok && filepath.IsLocal(rel) && filepath.Clean(rel) == rel {
			parts := strings.Split(rel, "/")
			for i, part := range parts {
				switch part {
				case id, "docker-" + id + ".scope", "libpod-" + id + ".scope":
					group = strings.Join(parts[:i+1], "/")
				}
			}
		}
	}
	if group == "" {
		return Usage{}, fmt.Errorf("no matching cgroup v2 membership")
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return Usage{}, err
	}
	defer root.Close()
	mem, err := root.ReadFile(group + "/memory.current")
	if err != nil {
		return Usage{}, err
	}
	memory, err := strconv.ParseUint(strings.TrimSpace(string(mem)), 10, 64)
	if err != nil {
		return Usage{}, err
	}
	cpu, err := root.ReadFile(group + "/cpu.stat")
	if err != nil {
		return Usage{}, err
	}
	for line := range strings.SplitSeq(string(cpu), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "usage_usec" {
			usage, err := strconv.ParseUint(fields[1], 10, 64)
			if err != nil {
				return Usage{}, err
			}
			return Usage{CPUUsageMicros: usage, MemoryBytes: memory}, nil
		}
	}
	return Usage{}, fmt.Errorf("missing CPU usage")
}
