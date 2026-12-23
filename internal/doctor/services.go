package doctor

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

type commandRunner func(context.Context, string, ...string) ([]byte, error)

// cappedOutput drains command output but retains at most 16 KiB in memory.
type cappedOutput struct {
	data      []byte
	truncated bool
}

func (b *cappedOutput) Write(p []byte) (int, error) {
	n := len(p)
	remaining := 16*1024 - len(b.data)
	if len(p) > remaining {
		p = p[:remaining]
		b.truncated = true
	}
	b.data = append(b.data, p...)
	return n, nil
}

func runCommand(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = 250 * time.Millisecond
	var out cappedOutput
	cmd.Stdout = &out
	// Stderr is discarded; raw runtime diagnostics may contain private data.
	err := cmd.Run()
	if out.truncated {
		return nil, errors.New("command output exceeded limit")
	}
	return out.data, err
}

// interrupted reports a subprocess inspection stopped by its context. A per-check
// deadline is distinguished from run cancellation; the runner replaces this with
// canceled() when the parent run itself ended.
func interrupted(name, category string, err error) Check {
	if errors.Is(err, context.DeadlineExceeded) {
		r := result(name, category, Unknown, "—", "Inspection did not finish within the per-check deadline; state was not established.")
		r.Reason = reasonTimeout
		r.interrupted = true
		return r
	}
	return canceled(name, category, err)
}

// unitProperties parses `systemctl show -p LoadState -p ActiveState` output and
// rejects anything other than exactly those two properties.
func unitProperties(out string) (load, active string, ok bool) {
	seen := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		key, value, found := strings.Cut(strings.TrimSpace(line), "=")
		if !found || (key != "LoadState" && key != "ActiveState") {
			return "", "", false
		}
		if _, dup := seen[key]; dup {
			return "", "", false
		}
		seen[key] = value
	}
	load, hasLoad := seen["LoadState"]
	active, hasActive := seen["ActiveState"]
	return load, active, hasLoad && hasActive && load != "" && active != ""
}

// validUnitName accepts systemd unit names such as getty@tty1.service.
func validUnitName(s string) bool {
	if len(s) == 0 || len(s) > 256 || !strings.Contains(s, ".") {
		return false
	}
	for _, ch := range s {
		if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || strings.ContainsRune(":_.@-\\", ch)) {
			return false
		}
	}
	return true
}

// parseFailedUnits reads `systemctl list-units --state=failed --no-legend`
// output. Older systemd versions prefix failed units with a bullet.
func parseFailedUnits(out string) ([]string, bool) {
	var units []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(line, "●"), "*"))
		if line == "" {
			continue
		}
		name := strings.Fields(line)[0]
		if !validUnitName(name) {
			return nil, false
		}
		units = append(units, name)
	}
	return units, true
}

func failedUnits(ctx context.Context, e sysEnv) Check {
	if r, ok := e.linuxOnly(labelFailedUnits, "Service"); ok {
		return r
	}
	b, err := e.run(ctx, "systemctl", "list-units", "--state=failed", "--no-legend", "--no-pager", "--plain")
	if ctx.Err() != nil {
		return interrupted(labelFailedUnits, "Service", ctx.Err())
	}
	if errors.Is(err, exec.ErrNotFound) {
		r := result(labelFailedUnits, "Service", Unknown, "—", "systemctl is not installed, so this host is not managed by systemd (common inside containers).")
		r.Reason = reasonUnsupported
		return r
	}
	if err != nil {
		return result(labelFailedUnits, "Service", Unknown, "—", "Unable to list systemd units; systemd may be unavailable, for example inside a container.")
	}
	units, ok := parseFailedUnits(string(b))
	if !ok {
		return result(labelFailedUnits, "Service", Unknown, "—", "Unexpected systemd output.")
	}
	if len(units) == 0 {
		return result(labelFailedUnits, "Service", Pass, "none", "systemd reports no failed units.")
	}
	// WARN, not FAIL: without declared intent a failed unit may be one nobody
	// needs. A configured unit that is not running is a FAIL of its own check.
	r := result(labelFailedUnits, "Service", Warn, fmt.Sprintf("%d failed", len(units)), fmt.Sprintf("systemd reports %d unit(s) in the failed state. Whether each one matters depends on what the host is for.", len(units)))
	r.Items = capItems(units)
	r.NextStep = "Review each unit with systemctl status and journalctl -u; run systemctl reset-failed only after the cause is understood."
	return r
}

func service(ctx context.Context, name string) Check { return serviceWithRunner(ctx, name, runCommand) }

// serviceWithRunner uses `systemctl show` rather than `is-active`, because
// is-active prints "inactive" for units that do not exist, which would turn a
// mistyped unit name into a FAIL instead of UNKNOWN.
func serviceWithRunner(ctx context.Context, name string, run commandRunner) Check {
	b, err := run(ctx, "systemctl", "show", "--property=LoadState", "--property=ActiveState", "--", name)
	if ctx.Err() != nil {
		return interrupted(name, "Service", ctx.Err())
	}
	if err != nil {
		return result(name, "Service", Unknown, "—", "Unable to determine systemd state; runtime, unit name or permissions may be unavailable.")
	}
	load, active, ok := unitProperties(string(b))
	if !ok {
		return result(name, "Service", Unknown, "—", "Unexpected systemd output.")
	}
	switch load {
	case "not-found":
		return result(name, "Service", Unknown, "—", "systemd does not know this unit; confirm the unit name.")
	case "loaded", "masked", "bad-setting", "error":
	default:
		return result(name, "Service", Unknown, "—", "Unexpected systemd load state.")
	}
	status := Unknown
	detail := ""
	switch active {
	case "active":
		status, detail = Pass, "systemd reports active; application behavior is not tested."
	case "inactive", "failed", "deactivating":
		status, detail = Fail, "systemd unit is not active."
	case "activating", "reloading", "refreshing", "maintenance":
		status, detail = Warn, "systemd unit is transitioning or requires maintenance."
	default:
		return result(name, "Service", Unknown, "—", "Unexpected systemd unit state.")
	}
	if load == "masked" {
		status, detail = Fail, "systemd unit is masked; new starts are blocked even if it is currently active."
	} else if load == "bad-setting" || load == "error" {
		status, detail = Fail, "systemd could not load the unit configuration; review its settings locally."
	}
	return result(name, "Service", status, active, detail)
}

func container(ctx context.Context, name string) Check {
	return containerWithRunner(ctx, name, runCommand)
}
func containerWithRunner(ctx context.Context, name string, run commandRunner) Check {
	b, err := run(ctx, "docker", "inspect", "--type", "container", "--format", "{{.State.Status}} {{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}", "--", name)
	if ctx.Err() != nil {
		return interrupted(name, "Container", ctx.Err())
	}
	if err != nil {
		return result(name, "Container", Unknown, "—", "Docker inspect failed; check runtime, container name and existing access.")
	}
	f := strings.Fields(string(b))
	if len(f) != 2 {
		return result(name, "Container", Unknown, "—", "Unexpected Docker status.")
	}
	switch f[0] {
	case "created", "restarting", "removing", "paused", "exited", "dead":
		return result(name, "Container", Fail, f[0], "Container is not running normally.")
	case "running":
	default:
		return result(name, "Container", Unknown, "—", "Unexpected Docker runtime state.")
	}
	switch f[1] {
	case "unhealthy":
		return result(name, "Container", Fail, "unhealthy", "Docker health probe reports unhealthy.")
	case "starting":
		return result(name, "Container", Warn, "starting", "Docker health probe is starting.")
	case "none":
		return result(name, "Container", Pass, "running", "Container running; no health probe configured. Application health is not established.")
	case "healthy":
		return result(name, "Container", Pass, "healthy", "Docker reports running with a healthy probe.")
	default:
		return result(name, "Container", Unknown, "—", "Unexpected Docker health state.")
	}
}
