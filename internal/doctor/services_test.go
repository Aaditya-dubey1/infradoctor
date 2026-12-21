package doctor

import (
	"context"
	"errors"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestServiceStatesAndArguments(t *testing.T) {
	unit := func(load, active string) string { return "LoadState=" + load + "\nActiveState=" + active + "\n" }
	for _, v := range []struct {
		output string
		err    error
		want   Status
		value  string
	}{
		{unit("loaded", "active"), nil, Pass, "active"},
		{"ActiveState=active\nLoadState=loaded\n", nil, Pass, "active"},
		{unit("loaded", "inactive"), nil, Fail, "inactive"},
		{unit("loaded", "failed"), nil, Fail, "failed"},
		{unit("loaded", "deactivating"), nil, Fail, "deactivating"},
		{unit("masked", "inactive"), nil, Fail, "inactive"},
		{unit("masked", "active"), nil, Fail, "active"},
		{unit("bad-setting", "inactive"), nil, Fail, "inactive"},
		{unit("error", "active"), nil, Fail, "active"},
		{unit("loaded", "activating"), nil, Warn, "activating"},
		{unit("loaded", "reloading"), nil, Warn, "reloading"},
		{unit("loaded", "maintenance"), nil, Warn, "maintenance"},
		{unit("loaded", "refreshing"), nil, Warn, "refreshing"},
		// A mistyped unit: systemd reports not-found, which is not evidence of an outage.
		{unit("not-found", "inactive"), nil, Unknown, "—"},
		{unit("loaded", "unknown-state"), nil, Unknown, "—"},
		{unit("unexpected-load", "active"), nil, Unknown, "—"},
		{unit("masked", "unknown-state"), nil, Unknown, "—"},
		{"LoadState=loaded\n", nil, Unknown, "—"},
		{unit("loaded", "active") + "LoadState=loaded\n", nil, Unknown, "—"},
		{unit("loaded", "active") + "MainPID=1\n", nil, Unknown, "—"},
		{"active", nil, Unknown, "—"},
		{unit("loaded", "active"), errors.New("permission failure"), Unknown, "—"},
		{"", exec.ErrNotFound, Unknown, "—"},
	} {
		run := func(ctx context.Context, name string, args ...string) ([]byte, error) {
			if name != "systemctl" || !reflect.DeepEqual(args, []string{"show", "--property=LoadState", "--property=ActiveState", "--", "app.service"}) {
				t.Fatalf("unsafe command: %s %q", name, args)
			}
			return []byte(v.output), v.err
		}
		if got := serviceWithRunner(context.Background(), "app.service", run); got.Status != v.want || got.Value != v.value {
			t.Errorf("%q: %+v", v.output, got)
		}
	}
	notFound := serviceWithRunner(context.Background(), "app.service", func(context.Context, string, ...string) ([]byte, error) {
		return []byte(unit("not-found", "inactive")), nil
	})
	if !strings.Contains(notFound.Detail, "unit name") {
		t.Errorf("not-found detail should point at the unit name: %+v", notFound)
	}
}

func TestPerCheckDeadlineIsNotRunDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancel()
	<-ctx.Done()
	run := func(context.Context, string, ...string) ([]byte, error) { return nil, context.DeadlineExceeded }
	for _, got := range []Check{serviceWithRunner(ctx, "app", run), containerWithRunner(ctx, "app", run)} {
		if got.Status != Unknown || !strings.Contains(got.Detail, "per-check deadline") || strings.Contains(got.Detail, "Run deadline") {
			t.Errorf("per-check deadline: %+v", got)
		}
	}
}

func TestContainerStatesAndArguments(t *testing.T) {
	for _, v := range []struct {
		output string
		err    error
		want   Status
	}{
		{"running healthy", nil, Pass}, {"running none", nil, Pass}, {"running starting", nil, Warn},
		{"running unhealthy", nil, Fail}, {"exited none", nil, Fail}, {"paused none", nil, Fail},
		{"unexpected none", nil, Unknown}, {"running secret-output", nil, Unknown}, {"malformed", nil, Unknown},
		{"", exec.ErrNotFound, Unknown}, {"", errors.New("private daemon error"), Unknown},
	} {
		run := func(ctx context.Context, name string, args ...string) ([]byte, error) {
			if name != "docker" || len(args) != 7 || args[0] != "inspect" || args[5] != "--" || args[6] != "app" {
				t.Fatalf("unsafe command: %s %q", name, args)
			}
			return []byte(v.output), v.err
		}
		got := containerWithRunner(context.Background(), "app", run)
		if got.Status != v.want || strings.Contains(got.Value, "secret-output") || strings.Contains(got.Detail, "private daemon") {
			t.Errorf("%s: %+v", v.output, got)
		}
	}
}

func TestCanceledCommandsAndOutputCap(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	run := func(context.Context, string, ...string) ([]byte, error) { return []byte("inactive"), nil }
	for _, got := range []Check{serviceWithRunner(ctx, "app", run), containerWithRunner(ctx, "app", run)} {
		if got.Status != Unknown {
			t.Errorf("canceled command: %+v", got)
		}
	}
	var out cappedOutput
	p := []byte(strings.Repeat("x", 20*1024))
	if n, err := out.Write(p); err != nil || n != len(p) || len(out.data) != 16*1024 || !out.truncated {
		t.Fatal("output cap failed")
	}
	if n, err := out.Write(p); err != nil || n != len(p) || len(out.data) != 16*1024 {
		t.Fatal("subsequent output cap failed")
	}
	bounded, stop := context.WithTimeout(context.Background(), time.Second)
	defer stop()
	if _, err := runCommand(bounded, "infradoctor-test-command-that-does-not-exist"); err == nil {
		t.Fatal("missing command accepted")
	}
}
