package doctor

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Built-in check labels that configuration may not reuse and redaction keeps.
const (
	environmentLabel  = "Execution environment"
	dockerDaemonLabel = "Docker daemon"
)

// envProbe abstracts the files and variables container detection reads.
type envProbe struct {
	goos     string
	exists   func(string) bool
	readFile func(string) ([]byte, error)
	getenv   func(string) string
}

// executionEnvironment reads the container markers through the system view;
// the probe's absolute paths are relative to its root.
func executionEnvironment(e sysEnv) Check {
	rel := func(p string) string { return strings.TrimPrefix(p, "/") }
	return environmentWith(envProbe{
		goos:     e.goos,
		exists:   func(p string) bool { ok, err := e.exists(rel(p)); return ok && err == nil },
		readFile: func(p string) ([]byte, error) { return e.read(rel(p)) },
		getenv:   e.env,
	})
}

// containerKind matches the type names systemd writes to /run/systemd/container.
func containerKind(s string) bool {
	if s == "" || len(s) > 32 {
		return false
	}
	for _, ch := range s {
		if !(ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '-') {
			return false
		}
	}
	return true
}

// containerMarker returns a description of the first container marker found.
// Detection is heuristic: these markers cover Docker, Podman, systemd-nspawn,
// LXC, Kubernetes and cgroup v1 runtimes, but a runtime can hide all of them.
func containerMarker(p envProbe) string {
	if p.exists("/.dockerenv") {
		return "/.dockerenv (Docker)"
	}
	if p.exists("/run/.containerenv") {
		return "/run/.containerenv (Podman)"
	}
	// systemd may classify WSL as a container; its /proc describes the WSL VM
	// itself, so it is treated as a host.
	if b, err := p.readFile("/run/systemd/container"); err == nil {
		kind := strings.TrimSpace(string(b))
		if kind != "wsl" {
			if containerKind(kind) {
				return "/run/systemd/container (" + kind + ")"
			}
			return "/run/systemd/container"
		}
	}
	if p.getenv("KUBERNETES_SERVICE_HOST") != "" {
		return "Kubernetes service environment"
	}
	if b, err := p.readFile("/proc/1/cgroup"); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			parts := strings.SplitN(line, ":", 3)
			if len(parts) != 3 {
				continue
			}
			for _, m := range []string{"/docker", "/kubepods", "/lxc", "/libpod", "/containerd", "/actions_job"} {
				if strings.Contains(parts[2], m) {
					return "/proc/1/cgroup (" + strings.TrimPrefix(m, "/") + ")"
				}
			}
		}
	}
	return ""
}

func environmentWith(p envProbe) Check {
	if p.goos != "linux" {
		r := result(environmentLabel, "Host", Unknown, "—", "Container detection requires Linux.")
		r.Reason = reasonUnsupported
		return r
	}
	marker := containerMarker(p)
	if marker == "" {
		return result(environmentLabel, "Host", Pass, "host", "No container markers found (/.dockerenv, /run/.containerenv, /run/systemd/container, Kubernetes environment, /proc/1/cgroup). Detection is a heuristic; virtual machines count as hosts.")
	}
	r := result(environmentLabel, "Host", Warn, "container", "Running inside a container (marker: "+marker+"). CPU, memory and load are read from /proc and usually describe the whole host, not this container's limits; storage results describe the container's filesystem view.")
	r.NextStep = "Run InfraDoctor directly on the host for host health; use the container runtime's own statistics (for example docker stats) for per-container limits."
	return r
}

// liveDockerEnv reads the process environment and files that decide the
// Docker CLI's target.
func liveDockerEnv() dockerEnv {
	host, err := os.Hostname()
	if err != nil {
		host = ""
	}
	return dockerEnv{localHost: host, getenv: os.Getenv, readFile: os.ReadFile}
}

// dockerEnv abstracts what decides the Docker CLI's target.
type dockerEnv struct {
	localHost string
	getenv    func(string) string
	readFile  func(string) ([]byte, error)
}

// dockerContextName follows the docker CLI: DOCKER_CONTEXT, then
// currentContext in $DOCKER_CONFIG/config.json or ~/.docker/config.json.
// It is only consulted when DOCKER_HOST is unset, which takes precedence.
func dockerContextName(e dockerEnv) string {
	if n := e.getenv("DOCKER_CONTEXT"); n != "" {
		return n
	}
	dir := e.getenv("DOCKER_CONFIG")
	if dir == "" {
		home := e.getenv("HOME")
		if home == "" {
			return ""
		}
		dir = filepath.Join(home, ".docker")
	}
	b, err := e.readFile(filepath.Join(dir, "config.json"))
	if err != nil {
		return ""
	}
	var cfg struct {
		CurrentContext string `json:"currentContext"`
	}
	if json.Unmarshal(b, &cfg) != nil {
		return ""
	}
	return cfg.CurrentContext
}

// validContextName matches the docker CLI's context name rule.
func validContextName(s string) bool {
	if s == "" || len(s) > 128 {
		return false
	}
	for i, ch := range s {
		alnum := ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9'
		if !alnum && (i == 0 || !strings.ContainsRune("_.+-", ch)) {
			return false
		}
	}
	return true
}

// localEndpoint reports whether a Docker endpoint addresses this machine: a
// Unix socket or named pipe, or TCP to a loopback address. Anything else,
// including ssh://, is treated as possibly remote.
func localEndpoint(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil {
		return false
	}
	switch u.Scheme {
	case "unix", "npipe":
		return true
	case "tcp", "http", "https":
		h := u.Hostname()
		if strings.EqualFold(h, "localhost") {
			return true
		}
		a, err := netip.ParseAddr(h)
		return err == nil && a.IsLoopback()
	}
	return false
}

const notInspected = " Containers were not inspected."

// sameHost compares hostnames case-insensitively by their first DNS label,
// so "web01" and "web01.example.internal" match.
func sameHost(a, b string) bool {
	a, _, _ = strings.Cut(a, ".")
	b, _, _ = strings.Cut(b, ".")
	return a != "" && strings.EqualFold(a, b)
}

// dockerDaemonWithRunner establishes which machine answers Docker commands.
// The docker CLI follows DOCKER_HOST and the active Docker context, which can
// point at another machine; container results would then describe that
// machine under this host's name. Two conditions must both hold for PASS: the
// CLI targets a local endpoint, and the daemon reports this host's hostname.
// Neither the endpoint nor the daemon's hostname is recorded, because either
// may be private. Container checks are inspected only after a PASS.
func dockerDaemonWithRunner(ctx context.Context, e dockerEnv, run commandRunner) Check {
	unknown := func(detail string) Check {
		return result(dockerDaemonLabel, "Container", Unknown, "—", detail+notInspected)
	}
	via, endpoint := "", ""
	if h := e.getenv("DOCKER_HOST"); h != "" {
		via, endpoint = "DOCKER_HOST", h
	} else if name := dockerContextName(e); name != "" && name != "default" {
		if !validContextName(name) {
			return unknown("The active Docker context name is not valid; the Docker target was not established.")
		}
		b, err := run(ctx, "docker", "context", "inspect", "--format", "{{.Endpoints.docker.Host}}", "--", name)
		if ctx.Err() != nil {
			return interrupted(dockerDaemonLabel, "Container", ctx.Err())
		}
		endpoint = strings.TrimSpace(string(b))
		if err != nil || endpoint == "" || strings.ContainsAny(endpoint, " \t\r\n") {
			return unknown("The active Docker context's endpoint could not be read; the Docker target was not established.")
		}
		via = "the active Docker context"
	}
	if endpoint != "" && !localEndpoint(endpoint) {
		r := result(dockerDaemonLabel, "Container", Warn, "remote target", "Docker commands are directed by "+via+" to a network endpoint rather than this host's socket; container results could describe another machine."+notInspected)
		r.NextStep = "Unset DOCKER_HOST or run docker context use default, so Docker targets this host's daemon; rerun before relying on container results."
		return r
	}
	b, err := run(ctx, "docker", "info", "--format", "{{.Name}}")
	if ctx.Err() != nil {
		return interrupted(dockerDaemonLabel, "Container", ctx.Err())
	}
	if errors.Is(err, exec.ErrNotFound) {
		r := unknown("The docker command is not installed.")
		r.Reason = reasonUnsupported
		return r
	}
	if err != nil {
		return unknown("Docker daemon could not be queried; container results cannot be attributed to a host.")
	}
	daemon := strings.TrimSpace(string(b))
	if daemon == "" || strings.ContainsAny(daemon, " \t\r\n") {
		return unknown("Unexpected Docker daemon output.")
	}
	note := ""
	if via != "" {
		note = " Docker target set by " + via + " (local endpoint)."
	}
	if sameHost(daemon, e.localHost) {
		return result(dockerDaemonLabel, "Container", Pass, "this host", "Docker targets a local endpoint and the daemon reports this host's hostname; container results describe this machine."+note)
	}
	r := result(dockerDaemonLabel, "Container", Warn, "other host", "Docker daemon reports a different hostname from this host; container results may describe another machine or a VM (such as Docker Desktop)."+note+notInspected)
	r.NextStep = "Check DOCKER_HOST and docker context show; point Docker at this host's daemon and rerun before relying on container results."
	return r
}

// dockerGate runs the Docker daemon check once and shares its result with the
// container checks, which wait for it. Like fsProbe, it runs in its own
// goroutine, with its own per-check deadline from when it starts.
type dockerGate struct {
	parent  context.Context
	timeout time.Duration
	check   func(context.Context) Check
	once    sync.Once
	done    chan struct{}
	result  Check
}

func (g *dockerGate) wait(ctx context.Context) (Check, error) {
	g.once.Do(func() {
		g.done = make(chan struct{})
		go func() {
			defer close(g.done)
			defer func() {
				if recover() != nil {
					g.result = internalError(dockerDaemonLabel, "Container")
				}
			}()
			c, cancel := context.WithTimeout(g.parent, g.timeout)
			defer cancel()
			g.result = g.check(c)
		}()
	})
	select {
	case <-g.done:
		return g.result, nil
	case <-ctx.Done():
		return Check{}, ctx.Err()
	}
}

func gatedDaemon(ctx context.Context, g *dockerGate) Check {
	d, err := g.wait(ctx)
	if err != nil {
		return interrupted(dockerDaemonLabel, "Container", err)
	}
	return d
}

// gatedContainer inspects a container only when the Docker daemon check
// confirmed that Docker commands reach this host's daemon.
func gatedContainer(ctx context.Context, g *dockerGate, name string, inspect func(context.Context, string) Check) Check {
	d, err := g.wait(ctx)
	if err != nil {
		return interrupted(name, "Container", err)
	}
	if d.Status != Pass {
		r := result(name, "Container", Unknown, "—", "Not inspected: the Docker daemon check did not confirm that Docker commands reach this host's daemon.")
		r.NextStep = "Resolve the Docker daemon finding, then rerun this check."
		r.Reason = reasonDependency
		return r
	}
	return inspect(ctx, name)
}
