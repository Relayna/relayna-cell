package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/sarattha/relayna-cell/internal/api"
	"github.com/sarattha/relayna-cell/internal/audit"
	"github.com/sarattha/relayna-cell/internal/engine"
	"github.com/sarattha/relayna-cell/internal/observer"
	"github.com/sarattha/relayna-cell/internal/runtime"
	"github.com/sarattha/relayna-cell/internal/taskinference"
	"github.com/sarattha/relayna-cell/pkg/cell"
)

func main() {
	if e := run(os.Args[1:], os.Stdout, os.Stderr); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
func run(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("cell-server", flag.ContinueOnError)
	flags.SetOutput(stderr)
	version := flags.Bool("version", false, "print server version and exit")
	data := flags.String("data-dir", "/var/lib/relayna-cell", "persistent state directory")
	rundir := flags.String("run-dir", "/run/relayna-cell", "Unix socket directory")
	containerEngine := flags.String("engine", "docker", "local rootful container engine: docker or podman")
	archiveDir := flags.String("audit-archive-dir", "", "absolute path to a private audit export archive")
	hotRetention := flags.Duration("audit-hot-retention", 24*time.Hour, "minimum age of an audit segment before archival")
	taskInferenceConfig := flags.String("task-inference-config", "", "owner-only SDK task inference configuration file")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("cell-server accepts no positional arguments")
	}
	if *version {
		_, err := fmt.Fprintln(stdout, "cell-server "+cell.Version)
		return err
	}
	if os.Geteuid() != 0 {
		return fmt.Errorf("run cell-server as root inside the dedicated Linux VM")
	}
	if e := os.MkdirAll(*rundir, 0700); e != nil {
		return e
	}
	// Exclusive lifetime lock protects the shared journal, sockets, and reconciliation.
	lock, e := os.OpenFile(filepath.Join(*rundir, "server.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return e
	}
	defer lock.Close()
	if e = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		return fmt.Errorf("another server is running: %w", e)
	}
	store, e := audit.Open(*data)
	if e != nil {
		return e
	}
	defer store.Close()
	if *archiveDir != "" {
		if *hotRetention <= 0 {
			return fmt.Errorf("audit hot retention must be positive")
		}
		if e = store.ArchiveExports(*archiveDir, time.Now().Add(-*hotRetention)); e != nil {
			return fmt.Errorf("prepare audit archive: %w", e)
		}
	}
	var backend engine.Backend
	switch *containerEngine {
	case "docker":
		docker, err := runtime.New()
		if err != nil {
			return err
		}
		defer docker.Client.Close()
		backend = docker
	case "podman":
		backend = &runtime.Podman{}
	default:
		return fmt.Errorf("unsupported engine %q; use docker or podman", *containerEngine)
	}
	m, e := engine.New(store, backend)
	if e != nil {
		return e
	}
	defer m.Close()
	if *taskInferenceConfig != "" {
		gateway, err := taskinference.Open(*taskInferenceConfig, m.Proxy.Log)
		if err != nil {
			return err
		}
		defer gateway.Close()
		m.Proxy.TaskInference = gateway.Serve
	}
	for _, name := range []string{"observer.sock", "api.sock"} {
		if e = os.Remove(filepath.Join(*rundir, name)); e != nil && !os.IsNotExist(e) {
			return e
		}
	}
	o, e := observer.Start(filepath.Join(*rundir, "observer.sock"), m.ObserverEvent, m.Fault, m.ObserverDisconnected)
	if e != nil {
		return e
	}
	defer o.Close()
	l, e := net.Listen("unix", filepath.Join(*rundir, "api.sock"))
	if e != nil {
		return e
	}
	defer l.Close()
	if e = os.Chmod(filepath.Join(*rundir, "api.sock"), 0600); e != nil {
		return e
	}
	proxyListener, e := net.Listen("tcp4", ":3128")
	if e != nil {
		return e
	}
	defer proxyListener.Close()
	srv := &http.Server{Handler: api.Handler(m), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
	proxy := &http.Server{Handler: m.Proxy, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
	errs := make(chan error, 2)
	go func() { errs <- srv.Serve(l) }()
	go func() { errs <- proxy.Serve(proxyListener) }()
	if e = store.Emit("", "", "control", "server.started", map[string]string{"runtime": runtime.RuntimeName, "engine": *containerEngine}); e != nil {
		return e
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if *archiveDir != "" {
		done := make(chan struct{})
		go func() {
			defer close(done)
			ticker := time.NewTicker(time.Minute)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case now := <-ticker.C:
					if err := store.ArchiveExports(*archiveDir, now.Add(-*hotRetention)); err != nil {
						fmt.Fprintf(os.Stderr, "audit archival failed: %v\n", err)
					}
				}
			}
		}()
		defer func() {
			stop()
			<-done
		}()
	}
	select {
	case <-ctx.Done():
	case e = <-errs:
	}
	m.Close()
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	srv.Shutdown(shutdown)
	proxy.Shutdown(shutdown)
	o.Close()
	return e
}
