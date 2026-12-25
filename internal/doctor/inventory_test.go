package doctor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"
)

// fakeContainers answers `docker ps` and `docker inspect` from fixture lines
// keyed by container ID; an ID listed but absent was removed after listing.
type fakeContainers struct {
	t        *testing.T
	ids      []string
	lines    map[string]string
	psOut    string // replaces the listing when set
	psErr    error
	batches  [][]string
	inspectE error
}

func (f *fakeContainers) run(_ context.Context, name string, args ...string) ([]byte, error) {
	switch {
	case name == "docker" && reflect.DeepEqual(args, []string{"ps", "--all", "--quiet"}):
		if f.psOut != "" {
			return []byte(f.psOut), f.psErr
		}
		return []byte(strings.Join(f.ids, "\n") + "\n"), f.psErr
	case name == "docker" && len(args) > 6 && reflect.DeepEqual(args[:6], []string{"inspect", "--type", "container", "--format", inventoryFormat, "--"}):
		ids := args[6:]
		f.batches = append(f.batches, ids)
		var out strings.Builder
		var err error = f.inspectE
		for _, id := range ids {
			if l, ok := f.lines[id]; ok {
				out.WriteString(l + "\n")
			} else {
				err = errors.New("exit status 1")
			}
		}
		return []byte(out.String()), err
	}
	f.t.Fatalf("unexpected command: %s %v", name, args)
	return nil, nil
}

// ctr is one container in inventoryFormat.
func ctr(name, status string, exit int, oom bool, restarts int, health, policy string) string {
	return fmt.Sprintf("/%s|%s|%d|%t|%d|%s|%s", name, status, exit, oom, restarts, health, policy)
}

func containersOf(t *testing.T, lines ...string) *fakeContainers {
	f := &fakeContainers{t: t, lines: map[string]string{}}
	for i, l := range lines {
		id := fmt.Sprintf("%012x", 0xa00000000000+i)
		f.ids = append(f.ids, id)
		f.lines[id] = l
	}
	return f
}

func gateWith(r Check) *dockerGate {
	return &dockerGate{parent: context.Background(), timeout: time.Second, check: func(context.Context) Check { return r }}
}

var localDaemon = result(dockerDaemonLabel, "Container", Pass, "this host", "d")

func TestContainerFindings(t *testing.T) {
	for _, tc := range []struct {
		line, want string
	}{
		{ctr("web", "running", 0, false, 0, "none", "always"), ""},
		{ctr("web", "running", 0, false, 0, "healthy", "always"), ""},
		{ctr("web", "running", 0, false, 0, "starting", "always"), ""},
		{ctr("web", "running", 0, false, 2, "unhealthy", "always"), "unhealthy, 2 restarts"},
		{ctr("web", "restarting", 1, false, 14, "none", "always"), "restarting, 14 restarts"},
		{ctr("web", "restarting", 137, true, 3, "none", "unless-stopped"), "restarting, OOM killed, 3 restarts"},
		{ctr("job", "exited", 137, true, 0, "none", "no"), "OOM killed"},
		{ctr("job", "exited", 1, false, 0, "none", "no"), "exited with code 1"},
		{ctr("job", "exited", 139, false, 0, "none", "on-failure"), "exited with code 139"},
		{ctr("job", "exited", 0, false, 0, "none", "no"), ""},
		{ctr("old", "exited", 137, false, 0, "none", "always"), ""},
		{ctr("old", "exited", 143, false, 0, "none", ""), ""},
		{ctr("old", "exited", 130, false, 0, "none", "no"), ""},
		{ctr("gone", "dead", 0, false, 0, "none", "no"), "dead"},
		{ctr("idle", "paused", 0, false, 0, "healthy", "no"), ""},
		{ctr("new", "created", 0, false, 0, "none", "no"), ""},
	} {
		cs, ok := parseInventory(tc.line)
		if !ok || len(cs) != 1 {
			t.Fatalf("parse %q", tc.line)
		}
		if got := cs[0].finding(); got != tc.want {
			t.Errorf("%q: finding %q, want %q", tc.line, got, tc.want)
		}
	}
	for _, bad := range []string{
		"web|running|0|false|0|none|always",            // no leading slash
		"/-web|running|0|false|0|none|always",          // invalid name
		"/web|running|0|false|0|none",                  // missing field
		"/web|running|0|false|0|none|always|extra",     // extra field
		"/web|sleeping|0|false|0|none|always",          // unknown state
		"/web|running|x|false|0|none|always",           // exit code
		"/web|running|0|maybe|0|none|always",           // OOM flag
		"/web|running|0|false|-1|none|always",          // restart count
		"/web|running|0|false|0|sick|always",           // health
		"/web|running|0|false|0|none|sometimes",        // policy
		"/web|running|999|false|0|none|always",         // exit code range
		"/a b|running|0|false|0|none|always",           // whitespace
		"/web|running|0|false|0|none|always\n/x|bad|1", // one bad line
	} {
		if _, ok := parseInventory(bad); ok {
			t.Errorf("accepted %q", bad)
		}
	}
	if ids, ok := parseContainerIDs("0123456789ab\n\nfedcba987654\n"); !ok || len(ids) != 2 {
		t.Errorf("ids: %q %v", ids, ok)
	}
	for _, bad := range []string{"0123456789AB", "short", "0123456789ab --format x", "-0123456789a"} {
		if _, ok := parseContainerIDs(bad); ok {
			t.Errorf("accepted ID %q", bad)
		}
	}
}

func TestDockerInventory(t *testing.T) {
	ctx := context.Background()
	mixed := containersOf(t,
		ctr("web", "running", 0, false, 0, "healthy", "always"),
		ctr("api", "running", 0, false, 1, "unhealthy", "always"),
		ctr("worker", "restarting", 1, false, 9, "none", "always"),
		ctr("migrate", "exited", 0, false, 0, "none", "no"),
		ctr("batch", "exited", 2, false, 0, "none", "no"),
	)
	r := dockerInventory(ctx, gateWith(localDaemon), mixed.run, nil)
	want := []string{"api: unhealthy, 1 restarts", "worker: restarting, 9 restarts", "batch: exited with code 2"}
	if r.Status != Warn || r.Value != "3 need attention" || !reflect.DeepEqual(r.Items, want) || r.NextStep != inventoryNextStep || r.Threshold != inventoryThreshold {
		t.Fatalf("mixed: %+v", r)
	}
	if !strings.Contains(r.Detail, "3 of 5 Docker containers on this host are") {
		t.Errorf("mixed detail: %q", r.Detail)
	}
	// Configured containers have their own results and are not counted again.
	r = dockerInventory(ctx, gateWith(localDaemon), mixed.run, []string{"api", "worker", "batch"})
	if r.Status != Pass || r.Value != "1 running, 1 stopped" || !strings.Contains(r.Detail, "outside the configured containers") {
		t.Fatalf("configured excluded: %+v", r)
	}
	healthy := containersOf(t, ctr("web", "running", 0, false, 0, "none", "always"), ctr("old", "exited", 137, false, 0, "none", "always"))
	if r := dockerInventory(ctx, gateWith(localDaemon), healthy.run, nil); r.Status != Pass || r.Value != "1 running, 1 stopped" || len(r.Items) != 0 {
		t.Fatalf("healthy: %+v", r)
	}
	one := containersOf(t, ctr("web", "running", 0, false, 0, "none", "always"))
	if r := dockerInventory(ctx, gateWith(localDaemon), one.run, nil); r.Status != Pass || !strings.HasPrefix(r.Detail, "The Docker container on this host is not") {
		t.Fatalf("one container: %+v", r)
	}
	if r := dockerInventory(ctx, gateWith(localDaemon), containersOf(t).run, nil); r.Status != Pass || r.Value != "none" {
		t.Fatalf("no containers: %+v", r)
	}
	// A container removed between listing and inspection is skipped.
	removed := containersOf(t, ctr("web", "running", 0, false, 0, "none", "always"))
	removed.ids = append(removed.ids, "0000deadbeef")
	if r := dockerInventory(ctx, gateWith(localDaemon), removed.run, nil); r.Status != Pass || r.Value != "1 running, 0 stopped" {
		t.Fatalf("removed meanwhile: %+v", r)
	}
	for _, tc := range []struct {
		name   string
		f      *fakeContainers
		detail string
	}{
		{"listing fails", &fakeContainers{t: t, psErr: errors.New("exit status 1")}, "Unable to list"},
		{"unexpected listing", &fakeContainers{t: t, psOut: "not-an-id\n"}, "Unexpected"},
		{"inspect fails", &fakeContainers{t: t, ids: []string{"0123456789ab"}, lines: map[string]string{}}, "Unexpected"},
		{"unexpected inspect", &fakeContainers{t: t, ids: []string{"0123456789ab"}, lines: map[string]string{"0123456789ab": "garbage"}}, "Unexpected"},
	} {
		if r := dockerInventory(ctx, gateWith(localDaemon), tc.f.run, nil); r.Status != Unknown || !strings.Contains(r.Detail, tc.detail) {
			t.Errorf("%s: %+v", tc.name, r)
		}
	}
}

// The daemon check decides whether containers are listed at all.
func TestDockerInventoryGate(t *testing.T) {
	ctx := context.Background()
	never := func(context.Context, string, ...string) ([]byte, error) {
		t.Fatal("containers listed without a confirmed local daemon")
		return nil, nil
	}
	notInstalled := result(dockerDaemonLabel, "Container", Unknown, "—", "not installed")
	notInstalled.Reason = reasonUnsupported
	remote := result(dockerDaemonLabel, "Container", Warn, "remote target", "d")
	remote.NextStep = "Unset DOCKER_HOST"
	timedOut := interrupted(dockerDaemonLabel, "Container", context.DeadlineExceeded)
	for _, tc := range []struct {
		name   string
		daemon Check
		status Status
		value  string
		reason string
		detail string
	}{
		{"not installed", notInstalled, Pass, "not installed", "", "not installed"},
		{"unreachable", result(dockerDaemonLabel, "Container", Unknown, "—", "d"), Unknown, "—", "", "could not be queried"},
		{"remote target", remote, Unknown, "—", reasonDependency, "another machine's daemon"},
		{"daemon timed out", timedOut, Unknown, "—", reasonTimeout, "did not answer"},
	} {
		r := dockerInventory(ctx, gateWith(tc.daemon), never, nil)
		if r.Status != tc.status || r.Value != tc.value || r.Reason != tc.reason || !strings.Contains(r.Detail, tc.detail) || r.NextStep == "" {
			t.Errorf("%s: %+v", tc.name, r)
		}
	}
	if r := dockerInventory(ctx, gateWith(remote), never, nil); r.NextStep != remote.NextStep {
		t.Errorf("remote next step: %q", r.NextStep)
	}
	// The per-check deadline ends a wait on a slow daemon check.
	release := make(chan struct{})
	defer close(release)
	slow := &dockerGate{parent: ctx, timeout: time.Minute, check: func(context.Context) Check { <-release; return localDaemon }}
	short, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	if r := dockerInventory(short, slow, never, nil); r.Status != Unknown || !r.interrupted || r.Reason != reasonTimeout {
		t.Fatalf("slow daemon: %+v", r)
	}
}

// Inspection is batched under the output cap and bounded per run.
func TestDockerInventoryBounds(t *testing.T) {
	var lines []string
	for i := 0; i < 85; i++ {
		lines = append(lines, ctr(fmt.Sprintf("svc-%02d", i), "running", 0, false, 0, "none", "always"))
	}
	f := containersOf(t, lines...)
	r := dockerInventory(context.Background(), gateWith(localDaemon), f.run, nil)
	if r.Status != Pass || r.Value != "85 running, 0 stopped" || len(f.batches) != 4 || len(f.batches[0]) != inspectBatch || len(f.batches[3]) != 10 {
		t.Fatalf("batches %d: %+v", len(f.batches), r)
	}
	// Each batch stays well under the 16 KiB command output cap even with
	// long Kubernetes-style names.
	long := ctr(strings.Repeat("k8s_container_", 36), "restarting", 255, true, 1000000, "unhealthy", "unless-stopped")
	if n := (len(long) + 1) * inspectBatch; n >= 16*1024 {
		t.Fatalf("batch output %d bytes exceeds the cap", n)
	}
	lines = nil
	for i := 0; i < maxContainers+50; i++ {
		lines = append(lines, ctr(fmt.Sprintf("c%d", i), "exited", 1, false, 0, "none", "no"))
	}
	f = containersOf(t, lines...)
	r = dockerInventory(context.Background(), gateWith(localDaemon), f.run, nil)
	inspected := 0
	for _, b := range f.batches {
		inspected += len(b)
	}
	if inspected != maxContainers || r.Value != fmt.Sprintf("%d need attention", maxContainers) || len(r.Items) != maxItems || !strings.Contains(r.Detail, "50 more were not inspected") {
		t.Fatalf("bounded: inspected %d, %+v", inspected, r)
	}
}

// Container names are private: they appear only in Items.
func TestDockerInventoryRedaction(t *testing.T) {
	f := containersOf(t, ctr("payments-secret", "restarting", 1, false, 3, "none", "always"))
	r := dockerInventory(context.Background(), gateWith(localDaemon), f.run, nil)
	r.ID = idInventory
	b, err := json.Marshal(RedactLabels(Report{Host: "h", Checks: []Check{r}}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "payments") || !strings.Contains(string(b), labelContainers) {
		t.Fatalf("redacted: %s", b)
	}
}

func TestDockerNotInstalled(t *testing.T) {
	fd := &fakeDocker{t: t, infoErr: &exec.Error{Name: "docker", Err: exec.ErrNotFound}}
	r := dockerDaemonWithRunner(context.Background(), dockerEnvFor("web01", nil, nil), fd.run)
	if r.Status != Unknown || r.Reason != reasonUnsupported || !strings.Contains(r.Detail, "not installed") {
		t.Fatalf("not installed: %+v", r)
	}
	// The inventory reads the shared result: no Docker means no containers.
	if inv := dockerInventory(context.Background(), gateWith(r), (&fakeContainers{t: t}).run, nil); inv.Status != Pass || inv.Value != "not installed" {
		t.Fatalf("inventory without Docker: %+v", inv)
	}
}
