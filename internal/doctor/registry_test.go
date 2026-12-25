package doctor

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// checkIndex returns the index of the first check with the ID.
func checkIndex(t *testing.T, r Report, id string) int {
	t.Helper()
	for i, c := range r.Checks {
		if c.ID == id {
			return i
		}
	}
	t.Fatalf("report has no %s check", id)
	return -1
}

func TestRegistryIsConsistent(t *testing.T) {
	idFormat := regexp.MustCompile(`^[a-z]+\.[a-z_]+$`)
	ids, labels := map[string]bool{}, map[string]bool{}
	for _, ct := range CheckTypes() {
		if !idFormat.MatchString(ct.ID) || ids[ct.ID] {
			t.Errorf("invalid or duplicate ID %q", ct.ID)
		}
		ids[ct.ID] = true
		if ct.Automatic && ct.Label == "" {
			t.Errorf("automatic check %s has no label", ct.ID)
		}
		if ct.Label != "" {
			if labels[ct.Label] {
				t.Errorf("duplicate label %q", ct.Label)
			}
			labels[ct.Label] = true
		}
		if ct.Summary == "" || ct.Privileges == "" || !strings.HasPrefix(ct.ID, strings.ToLower(ct.Category)+".") {
			t.Errorf("incomplete registry entry: %+v", ct)
		}
	}
	// CheckTypes returns a copy.
	CheckTypes()[0].ID = "changed"
	if checkTypes[0].ID == "changed" {
		t.Fatal("CheckTypes exposes the registry")
	}
}

// fixtureEnv is a Linux system made of in-memory files; no command or clock
// is available unless a test sets one.
func fixtureEnv(files map[string]string) sysEnv {
	m := fstest.MapFS{}
	for name, body := range files {
		m[name] = &fstest.MapFile{Data: []byte(body)}
	}
	return sysEnv{
		fs:   m,
		goos: "linux",
		run: func(context.Context, string, ...string) ([]byte, error) {
			return nil, errors.New("fixture has no commands")
		},
		clock:  func() (clockState, error) { return clockState{}, errClockUnsupported },
		statfs: func(string) (fsStats, error) { return fsStats{}, errors.New("fixture has no filesystems") },
	}
}

func fullConfig() Config {
	c := DefaultConfig()
	c.TCP = []Endpoint{{Name: "db", Target: "127.0.0.1:1"}}
	c.HTTP = []Endpoint{{Name: "web", Target: "http://127.0.0.1:1/"}}
	c.Services = []string{"nginx.service"}
	c.Containers = []string{"cache"}
	return c
}

func TestPlanUsesRegisteredIDsAndLabels(t *testing.T) {
	jobs := plan(context.Background(), fullConfig(), fixtureEnv(nil))
	seen := map[string]bool{}
	for _, j := range jobs {
		ct, ok := checkType(j.id)
		if !ok || ct.Category != j.category {
			t.Errorf("job %+v does not match the registry", j)
		}
		if ct.Label != "" && j.name != ct.Label {
			t.Errorf("job %s named %q, registry says %q", j.id, j.name, ct.Label)
		}
		seen[j.id] = true
	}
	for _, ct := range CheckTypes() {
		if !seen[ct.ID] {
			t.Errorf("registered check %s is never planned", ct.ID)
		}
	}
}

func TestDisableSkipsAutomaticChecks(t *testing.T) {
	c := DefaultConfig()
	c.Disable = []string{idFailedUnits, idTimeSync}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, j := range plan(context.Background(), c, fixtureEnv(nil)) {
		if j.id == idFailedUnits || j.id == idTimeSync {
			t.Errorf("disabled check planned: %s", j.id)
		}
	}
	for _, bad := range [][]string{
		{"host.nope"},             // unknown
		{idCapacity},              // configured, not automatic: remove the mount instead
		{idDocker},                // added with containers
		{idSwap, idSwap},          // duplicate
		{"Swap utilization"},      // a label, not an ID
		{strings.ToUpper(idSwap)}, // IDs are exact
	} {
		c.Disable = bad
		if err := c.Validate(); err == nil {
			t.Errorf("disable %v accepted", bad)
		}
	}
	if _, err := parseConfig([]byte(`{"disable":["host.swap","service.failed_units"]}`)); err != nil {
		t.Fatalf("disable rejected in a configuration file: %v", err)
	}
}

func TestBuiltInLabelsAreReserved(t *testing.T) {
	for _, label := range []string{labelSwap, labelFailedUnits, labelRAID, dockerDaemonLabel, environmentLabel} {
		c := DefaultConfig()
		c.TCP = []Endpoint{{Name: label, Target: "127.0.0.1:1"}}
		if err := c.Validate(); err == nil {
			t.Errorf("configured check may claim built-in label %q", label)
		}
	}
}

func TestEveryResultCarriesItsID(t *testing.T) {
	c := DefaultConfig()
	c.Mounts = []string{}
	r, err := collect(context.Background(), c, fixtureEnv(map[string]string{"proc/meminfo": "SwapTotal: 0 kB\nSwapFree: 0 kB\n"}))
	if err != nil {
		t.Fatal(err)
	}
	for _, ch := range r.Checks {
		if _, ok := checkType(ch.ID); !ok {
			t.Errorf("result without a registered ID: %+v", ch)
		}
	}
	// A canceled run still records IDs.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r, err = collect(ctx, c, fixtureEnv(nil))
	if err != nil {
		t.Fatal(err)
	}
	for _, ch := range r.Checks {
		if ch.ID == "" || ch.Status != Unknown {
			t.Errorf("canceled result: %+v", ch)
		}
	}
}

// A panic in a goroutine a check starts must not end the process; it becomes
// UNKNOWN for every result that depends on it.
func TestPanicsInChildGoroutinesAreContained(t *testing.T) {
	c := DefaultConfig()
	p := &fsProbe{mount: "/data", stat: func(string) (fsStats, error) { panic("fixture") }}
	for _, r := range []Check{disk(context.Background(), p, c), inodes(context.Background(), p, c)} {
		if r.Status != Unknown || !strings.Contains(r.Detail, "internal error") {
			t.Errorf("panicking statfs: %+v", r)
		}
	}
	g := &dockerGate{parent: context.Background(), timeout: time.Second, check: func(context.Context) Check { panic("fixture") }}
	if r := gatedDaemon(context.Background(), g); r.Status != Unknown || !strings.Contains(r.Detail, "internal error") {
		t.Errorf("panicking daemon check: %+v", r)
	}
	inspected := false
	r := gatedContainer(context.Background(), g, "cache", func(context.Context, string) Check { inspected = true; return Check{} })
	if r.Status != Unknown || inspected {
		t.Errorf("container inspected after a failed gate: %+v", r)
	}
}
