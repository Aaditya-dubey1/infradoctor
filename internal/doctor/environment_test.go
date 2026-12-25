package doctor

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A statfs call that never returns must not hold the run: both checks of the
// mount end at their deadline, and the call is made only once.
func TestStalledMountIsBounded(t *testing.T) {
	release := make(chan struct{})
	var calls atomic.Int32
	p := &fsProbe{mount: "/mnt/nfs", stat: func(string) (fsStats, error) {
		calls.Add(1)
		<-release
		return fsStats{Blocks: 100, Bfree: 50, Bavail: 50, Files: 10, Ffree: 5}, nil
	}}
	c := DefaultConfig()
	jobs := []job{
		{name: "/mnt/nfs", category: "Storage", run: func(ctx context.Context) Check { return disk(ctx, p, c) }},
		{name: inodeLabel("/mnt/nfs"), category: "Storage", run: func(ctx context.Context) Check { return inodes(ctx, p, c) }},
	}
	start := time.Now()
	got := runJobs(context.Background(), 2, 50*time.Millisecond, jobs)
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("stalled mount held the run for %v", elapsed)
	}
	for _, r := range got {
		if r.Status != Unknown || r.Detail != stalledFSDetail || r.NextStep != stalledFSNextStep {
			t.Fatalf("stalled mount result: %+v", r)
		}
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("statfs calls: %d", n)
	}
	// Once the call returns, the shared result is used without a second call.
	close(release)
	if r := disk(context.Background(), p, c); r.Status != Pass || r.Value != "50.0%" || calls.Load() != 1 {
		t.Fatalf("after release: %+v calls=%d", r, calls.Load())
	}
}

func TestStalledMountUnderRunCancellation(t *testing.T) {
	p := &fsProbe{mount: "/mnt/nfs", stat: func(string) (fsStats, error) { select {} }}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	got := runJobs(ctx, 1, 5*time.Second, []job{{name: "/mnt/nfs", category: "Storage", run: func(ctx context.Context) Check { return disk(ctx, p, DefaultConfig()) }}})
	if got[0].Status != Unknown || got[0].Detail != "Run deadline reached; state was not established." {
		t.Fatalf("run deadline result: %+v", got[0])
	}
}

func TestFilesystemProbeOutcomes(t *testing.T) {
	c := DefaultConfig()
	probe := func(st fsStats, err error) *fsProbe {
		return &fsProbe{mount: "/", stat: func(string) (fsStats, error) { return st, err }}
	}
	if r := disk(context.Background(), probe(fsStats{}, errFSUnsupported), c); r.Status != Unknown || !strings.Contains(r.Detail, "require Linux") {
		t.Fatalf("unsupported: %+v", r)
	}
	if r := inodes(context.Background(), probe(fsStats{}, errors.New("permission denied")), c); r.Status != Unknown || r.Detail != unknownFSDetail || r.Name != "Inodes /" {
		t.Fatalf("statfs error: %+v", r)
	}
	if r := disk(context.Background(), probe(fsStats{Blocks: 0}, nil), c); r.Status != Unknown {
		t.Fatalf("invalid counters: %+v", r)
	}
	if r := inodes(context.Background(), probe(fsStats{Blocks: 1, Files: 100, Ffree: 1}, nil), c); r.Status != Fail || r.Value != "99.0%" {
		t.Fatalf("inode usage: %+v", r)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	blocked := &fsProbe{mount: "/", stat: func(string) (fsStats, error) { select {} }}
	if r := disk(ctx, blocked, c); r.Status != Unknown || r.Detail != "Run canceled; state was not established." {
		t.Fatalf("canceled: %+v", r)
	}
}

type fakeEnv struct {
	files map[string]string
	env   map[string]string
}

func (f fakeEnv) probe(goos string) envProbe {
	return envProbe{
		goos:   goos,
		exists: func(p string) bool { _, ok := f.files[p]; return ok },
		readFile: func(p string) ([]byte, error) {
			if s, ok := f.files[p]; ok {
				return []byte(s), nil
			}
			return nil, errors.New("not found")
		},
		getenv: func(k string) string { return f.env[k] },
	}
}

func TestContainerDetection(t *testing.T) {
	hostCgroup := "0::/init.scope\n"
	for _, tc := range []struct {
		name   string
		env    fakeEnv
		status Status
		marker string
	}{
		{"plain host, cgroup v2", fakeEnv{files: map[string]string{"/proc/1/cgroup": hostCgroup}}, Pass, ""},
		{"plain host, cgroup v1", fakeEnv{files: map[string]string{"/proc/1/cgroup": "12:pids:/init.scope\n1:name=systemd:/init.scope\n"}}, Pass, ""},
		{"docker", fakeEnv{files: map[string]string{"/.dockerenv": "", "/proc/1/cgroup": hostCgroup}}, Warn, "/.dockerenv (Docker)"},
		{"podman", fakeEnv{files: map[string]string{"/run/.containerenv": ""}}, Warn, "/run/.containerenv (Podman)"},
		{"nspawn", fakeEnv{files: map[string]string{"/run/systemd/container": "systemd-nspawn\n"}}, Warn, "(systemd-nspawn)"},
		{"lxc", fakeEnv{files: map[string]string{"/run/systemd/container": "lxc"}}, Warn, "(lxc)"},
		{"odd systemd value not echoed", fakeEnv{files: map[string]string{"/run/systemd/container": "<b>x</b>"}}, Warn, "marker: /run/systemd/container)"},
		{"wsl is a host", fakeEnv{files: map[string]string{"/run/systemd/container": "wsl"}}, Pass, ""},
		{"kubernetes", fakeEnv{env: map[string]string{"KUBERNETES_SERVICE_HOST": "10.0.0.1"}}, Warn, "Kubernetes"},
		{"cgroup v1 docker", fakeEnv{files: map[string]string{"/proc/1/cgroup": "12:pids:/docker/abc123\n"}}, Warn, "/proc/1/cgroup (docker)"},
		{"cgroup v1 kubepods", fakeEnv{files: map[string]string{"/proc/1/cgroup": "3:cpu:/kubepods/burstable/pod1/x\n"}}, Warn, "(kubepods)"},
	} {
		r := environmentWith(tc.env.probe("linux"))
		if r.Name != environmentLabel || r.Category != "Host" || r.Status != tc.status || !strings.Contains(r.Detail, tc.marker) || r.NextStep == "" {
			t.Errorf("%s: %+v", tc.name, r)
		}
		if tc.status == Warn && (r.Value != "container" || !strings.Contains(r.NextStep, "on the host")) {
			t.Errorf("%s: container advice missing: %+v", tc.name, r)
		}
		if strings.Contains(r.Detail, "<b>") || strings.Contains(r.Detail, "abc123") || strings.Contains(r.Detail, "10.0.0.1") {
			t.Errorf("%s: raw marker content leaked: %q", tc.name, r.Detail)
		}
	}
	if r := environmentWith(fakeEnv{}.probe("windows")); r.Status != Unknown {
		t.Fatalf("non-Linux: %+v", r)
	}
}

// fakeDocker answers `docker info` and `docker context inspect`, recording calls.
type fakeDocker struct {
	t        *testing.T
	daemon   string
	infoErr  error
	endpoint string
	ctxErr   error
	calls    []string
}

func (f *fakeDocker) run(_ context.Context, name string, args ...string) ([]byte, error) {
	switch {
	case name == "docker" && reflect.DeepEqual(args, []string{"info", "--format", "{{.Name}}"}):
		f.calls = append(f.calls, "info")
		return []byte(f.daemon), f.infoErr
	case name == "docker" && len(args) == 6 && args[0] == "context" && args[1] == "inspect" && args[4] == "--":
		f.calls = append(f.calls, "context:"+args[5])
		return []byte(f.endpoint), f.ctxErr
	}
	f.t.Fatalf("unexpected command: %s %v", name, args)
	return nil, nil
}

func dockerEnvFor(local string, env map[string]string, files map[string]string) dockerEnv {
	return dockerEnv{
		localHost: local,
		getenv:    func(k string) string { return env[k] },
		readFile: func(p string) ([]byte, error) {
			if s, ok := files[filepath.ToSlash(p)]; ok {
				return []byte(s), nil
			}
			return nil, errors.New("not found")
		},
	}
}

func TestDockerDaemonTarget(t *testing.T) {
	ctx := context.Background()
	home := map[string]string{"HOME": "/home/ops"}
	for _, tc := range []struct {
		name     string
		local    string
		env      map[string]string
		files    map[string]string
		docker   fakeDocker
		status   Status
		value    string
		contains string
		calls    []string
	}{
		{"local default", "web01", home, nil, fakeDocker{daemon: "web01\n"}, Pass, "this host", "describe this machine", []string{"info"}},
		{"fqdn match", "web01.example.internal", nil, nil, fakeDocker{daemon: "WEB01"}, Pass, "this host", "local endpoint", []string{"info"}},
		{"hostname differs", "web01", nil, nil, fakeDocker{daemon: "db-secret-07"}, Warn, "other host", "another machine", []string{"info"}},
		{"no local hostname", "", nil, nil, fakeDocker{daemon: "web01"}, Warn, "other host", "different hostname", []string{"info"}},
		{"DOCKER_HOST unix socket", "web01", map[string]string{"DOCKER_HOST": "unix:///run/user/1000/docker.sock"}, nil, fakeDocker{daemon: "web01"}, Pass, "this host", "set by DOCKER_HOST (local endpoint)", []string{"info"}},
		{"DOCKER_HOST loopback tcp", "web01", map[string]string{"DOCKER_HOST": "tcp://127.0.0.1:2375"}, nil, fakeDocker{daemon: "web01"}, Pass, "this host", "local endpoint", []string{"info"}},
		{"DOCKER_HOST localhost", "web01", map[string]string{"DOCKER_HOST": "tcp://localhost:2375"}, nil, fakeDocker{daemon: "web01"}, Pass, "this host", "local endpoint", []string{"info"}},
		// A matching hostname does not excuse a network target: no daemon query at all.
		{"DOCKER_HOST remote, same hostname", "web01", map[string]string{"DOCKER_HOST": "tcp://10.1.2.3:2376"}, nil, fakeDocker{daemon: "web01"}, Warn, "remote target", "DOCKER_HOST", nil},
		{"DOCKER_HOST ssh", "web01", map[string]string{"DOCKER_HOST": "ssh://ops@10.1.2.3"}, nil, fakeDocker{daemon: "web01"}, Warn, "remote target", "network endpoint", nil},
		{"DOCKER_HOST overrides context", "web01", map[string]string{"DOCKER_HOST": "unix:///var/run/docker.sock", "DOCKER_CONTEXT": "prod-cluster"}, nil, fakeDocker{daemon: "web01"}, Pass, "this host", "DOCKER_HOST", []string{"info"}},
		{"DOCKER_CONTEXT remote", "web01", map[string]string{"DOCKER_CONTEXT": "prod-cluster"}, nil, fakeDocker{daemon: "web01", endpoint: "tcp://10.1.2.3:2376\n"}, Warn, "remote target", "the active Docker context", []string{"context:prod-cluster"}},
		{"config.json context remote", "web01", home, map[string]string{"/home/ops/.docker/config.json": `{"currentContext":"prod-cluster"}`}, fakeDocker{daemon: "web01", endpoint: "ssh://ops@10.1.2.3"}, Warn, "remote target", "Docker context", []string{"context:prod-cluster"}},
		{"DOCKER_CONFIG context local", "web01", map[string]string{"DOCKER_CONFIG": "/etc/dockercfg"}, map[string]string{"/etc/dockercfg/config.json": `{"currentContext":"rootless"}`}, fakeDocker{daemon: "web01", endpoint: "unix:///run/user/1000/docker.sock"}, Pass, "this host", "active Docker context (local endpoint)", []string{"context:rootless", "info"}},
		{"config.json default context", "web01", home, map[string]string{"/home/ops/.docker/config.json": `{"currentContext":"default"}`}, fakeDocker{daemon: "web01"}, Pass, "this host", "describe this machine", []string{"info"}},
		{"unreadable config.json", "web01", home, map[string]string{"/home/ops/.docker/config.json": `{`}, fakeDocker{daemon: "web01"}, Pass, "this host", "describe", []string{"info"}},
		{"invalid context name", "web01", map[string]string{"DOCKER_CONTEXT": "-H=tcp://x"}, nil, fakeDocker{}, Unknown, "—", "context name is not valid", nil},
		{"context inspect fails", "web01", map[string]string{"DOCKER_CONTEXT": "gone"}, nil, fakeDocker{ctxErr: errors.New("exit status 1")}, Unknown, "—", "endpoint could not be read", []string{"context:gone"}},
		{"empty output", "web01", nil, nil, fakeDocker{daemon: ""}, Unknown, "—", "Unexpected", []string{"info"}},
		{"malformed output", "web01", nil, nil, fakeDocker{daemon: "two words"}, Unknown, "—", "Unexpected", []string{"info"}},
		{"daemon unreachable", "web01", nil, nil, fakeDocker{infoErr: errors.New("exit status 1")}, Unknown, "—", "could not be queried", []string{"info"}},
	} {
		fd := tc.docker
		fd.t = t
		r := dockerDaemonWithRunner(ctx, dockerEnvFor(tc.local, tc.env, tc.files), fd.run)
		if r.Name != dockerDaemonLabel || r.Status != tc.status || r.Value != tc.value || !strings.Contains(r.Detail, tc.contains) || !reflect.DeepEqual(fd.calls, tc.calls) {
			t.Errorf("%s: %+v calls=%v", tc.name, r, fd.calls)
		}
		if (r.Status != Pass) != strings.Contains(r.Detail, "Containers were not inspected") {
			t.Errorf("%s: not-inspected note mismatch: %q", tc.name, r.Detail)
		}
		for _, private := range []string{"db-secret-07", "10.1.2.3", "prod-cluster", "rootless", "/run/user/1000", "ops@"} {
			if strings.Contains(r.Detail+r.Value+r.NextStep, private) {
				t.Errorf("%s: Docker target recorded: %+v", tc.name, r)
			}
		}
		if tc.status == Warn && !strings.Contains(r.NextStep, "DOCKER_HOST") {
			t.Errorf("%s: missing remediation: %+v", tc.name, r)
		}
	}
	deadline, cancel := context.WithTimeout(ctx, time.Nanosecond)
	defer cancel()
	<-deadline.Done()
	fd := &fakeDocker{t: t, infoErr: deadline.Err()}
	if r := dockerDaemonWithRunner(deadline, dockerEnvFor("web01", nil, nil), fd.run); r.Status != Unknown || !r.interrupted {
		t.Fatalf("deadline: %+v", r)
	}
}

func TestLocalEndpoint(t *testing.T) {
	for ep, want := range map[string]bool{
		"unix:///var/run/docker.sock": true, "npipe:////./pipe/docker_engine": true,
		"tcp://127.0.0.1:2375": true, "tcp://[::1]:2375": true, "tcp://LOCALHOST:2375": true,
		"tcp://10.0.0.5:2376": false, "tcp://docker.example.com:2376": false, "ssh://user@localhost": false,
		"fd://": false, "/var/run/docker.sock": false, "%zz": false,
	} {
		if got := localEndpoint(ep); got != want {
			t.Errorf("%q: got %v", ep, got)
		}
	}
	for name, want := range map[string]bool{"default": true, "prod-cluster": true, "a.b_c+d": true, "-H": false, "": false, "has space": false, ".hidden": false} {
		if got := validContextName(name); got != want {
			t.Errorf("context name %q: got %v", name, got)
		}
	}
}

// Containers are inspected only after the Docker daemon check passes; the
// daemon check runs once however many containers wait for it.
func TestDockerGate(t *testing.T) {
	var checks atomic.Int32
	gate := func(status Status) *dockerGate {
		return &dockerGate{parent: context.Background(), timeout: time.Second, check: func(context.Context) Check {
			checks.Add(1)
			return result(dockerDaemonLabel, "Container", status, "x", "d")
		}}
	}
	var inspected atomic.Int32
	inspect := func(_ context.Context, name string) Check {
		inspected.Add(1)
		return result(name, "Container", Pass, "healthy", "probe")
	}
	g := gate(Pass)
	jobs := []job{{name: dockerDaemonLabel, category: "Container", run: func(ctx context.Context) Check { return gatedDaemon(ctx, g) }}}
	for _, n := range []string{"a", "b", "c"} {
		jobs = append(jobs, job{name: n, category: "Container", run: func(ctx context.Context) Check { return gatedContainer(ctx, g, n, inspect) }})
	}
	got := runJobs(context.Background(), 4, time.Second, jobs)
	if checks.Load() != 1 || inspected.Load() != 3 || got[0].Status != Pass || got[3].Value != "healthy" {
		t.Fatalf("passing gate: checks=%d inspected=%d %+v", checks.Load(), inspected.Load(), got)
	}
	for _, s := range []Status{Warn, Unknown} {
		inspected.Store(0)
		g := gate(s)
		r := gatedContainer(context.Background(), g, "app", inspect)
		if inspected.Load() != 0 || r.Status != Unknown || !strings.HasPrefix(r.Detail, "Not inspected") || !strings.Contains(r.NextStep, "Docker daemon finding") {
			t.Fatalf("%s gate inspected or misreported: %+v", s, r)
		}
	}
	// A daemon check slower than a waiting container's deadline: that container
	// reports its own per-check deadline; the daemon result is still shared.
	release := make(chan struct{})
	slow := &dockerGate{parent: context.Background(), timeout: time.Minute, check: func(context.Context) Check {
		<-release
		return result(dockerDaemonLabel, "Container", Pass, "this host", "d")
	}}
	short, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if r := gatedContainer(short, slow, "app", inspect); r.Status != Unknown || !r.interrupted || !strings.Contains(r.Detail, "per-check deadline") {
		t.Fatalf("slow gate: %+v", r)
	}
	close(release)
	if r := gatedDaemon(context.Background(), slow); r.Status != Pass {
		t.Fatalf("shared result: %+v", r)
	}
}

func TestStatusMatchesDisplayedRounding(t *testing.T) {
	c := DefaultConfig()
	for _, tc := range []struct {
		p      float64
		value  string
		status Status
	}{
		{79.94, "79.9%", Pass}, {79.95, "80.0%", Warn}, {79.96, "80.0%", Warn}, {80, "80.0%", Warn},
		{94.94, "94.9%", Warn}, {94.96, "95.0%", Fail}, {99.99, "100.0%", Fail}, {0.04, "0.0%", Pass},
	} {
		r := utilization("x", "Host", tc.p, c, "d")
		if r.Value != tc.value || r.Status != tc.status || r.Measure == nil || fmt.Sprintf("%.1f%%", r.Measure.Value) != tc.value {
			t.Errorf("%v: %+v", tc.p, r)
		}
	}
}

func TestBuiltInLabelsReservedAndKept(t *testing.T) {
	for _, name := range []string{environmentLabel, dockerDaemonLabel} {
		c := DefaultConfig()
		c.TCP = []Endpoint{{Name: name, Target: "localhost:5432"}}
		if c.Validate() == nil {
			t.Errorf("%q accepted as a configured label", name)
		}
	}
	r := Report{Host: "h", Checks: []Check{
		{Name: environmentLabel, Category: "Host"},
		{Name: dockerDaemonLabel, Category: "Container"},
		{Name: "payments-api", Category: "Container"},
	}}
	got := RedactLabels(r).Checks
	if got[0].Name != environmentLabel || got[1].Name != dockerDaemonLabel || got[2].Name != "Container check 1" {
		t.Fatalf("redaction: %+v", got)
	}
}

func TestCollectAddsDockerDaemonOnlyForContainers(t *testing.T) {
	c := DefaultConfig()
	c.Mounts = nil
	c.TimeoutSeconds = 1
	r, err := Collect(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	if r.Checks[0].Name != environmentLabel {
		t.Fatalf("first check: %+v", r.Checks[0])
	}
	for _, ch := range r.Checks {
		if ch.Name == dockerDaemonLabel {
			t.Fatal("Docker daemon check added without containers")
		}
	}
	c.Containers = []string{"app"}
	if r, err = Collect(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	// The daemon and configured containers come before the inventory, which
	// shares the daemon check and is always last.
	n := len(r.Checks)
	if n < 3 || r.Checks[n-3].Name != dockerDaemonLabel || r.Checks[n-2].Name != "app" || r.Checks[n-1].ID != idInventory {
		t.Fatalf("container checks: %+v", r.Checks)
	}
}
