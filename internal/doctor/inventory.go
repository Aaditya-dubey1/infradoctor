package doctor

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// inventoryFormat is one line per container for docker inspect. Fields are
// separated by "|", which container names, states and policies cannot contain.
const inventoryFormat = "{{.Name}}|{{.State.Status}}|{{.State.ExitCode}}|{{.State.OOMKilled}}|{{.RestartCount}}|{{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}|{{.HostConfig.RestartPolicy.Name}}"

const (
	// maxContainers bounds the containers one collection inspects.
	maxContainers = 200
	// inspectBatch keeps each docker inspect output under the 16 KiB cap,
	// even with long Kubernetes-style names.
	inspectBatch = 25
)

type containerState struct {
	name, status, health string
	exitCode, restarts   int
	oomKilled            bool
}

func validContainerID(s string) bool {
	if len(s) < 12 || len(s) > 64 {
		return false
	}
	for _, ch := range s {
		if !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'f') {
			return false
		}
	}
	return true
}

// validContainerName matches Docker's name rule: [a-zA-Z0-9][a-zA-Z0-9_.-]*.
func validContainerName(s string) bool {
	if s == "" || len(s) > 512 {
		return false
	}
	for i, ch := range s {
		alnum := ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9'
		if !alnum && (i == 0 || !strings.ContainsRune("_.-", ch)) {
			return false
		}
	}
	return true
}

// parseContainerIDs reads `docker ps --all --quiet` output.
func parseContainerIDs(out string) ([]string, bool) {
	var ids []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if !validContainerID(line) {
			return nil, false
		}
		ids = append(ids, line)
	}
	return ids, true
}

// parseInventory reads docker inspect output in inventoryFormat.
func parseInventory(out string) ([]containerState, bool) {
	var cs []containerState
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		f := strings.Split(line, "|")
		if len(f) != 7 {
			return nil, false
		}
		c := containerState{name: strings.TrimPrefix(f[0], "/"), status: f[1], health: f[5]}
		var err1, err2 error
		c.exitCode, err1 = strconv.Atoi(f[2])
		c.restarts, err2 = strconv.Atoi(f[4])
		switch {
		case !strings.HasPrefix(f[0], "/") || !validContainerName(c.name), err1 != nil, err2 != nil, c.restarts < 0, c.exitCode < -1 || c.exitCode > 255:
			return nil, false
		}
		switch f[3] {
		case "true":
			c.oomKilled = true
		case "false":
		default:
			return nil, false
		}
		switch c.status {
		case "created", "running", "paused", "restarting", "removing", "exited", "dead":
		default:
			return nil, false
		}
		switch c.health {
		case "none", "starting", "healthy", "unhealthy":
		default:
			return nil, false
		}
		switch f[6] {
		case "", "no", "always", "unless-stopped", "on-failure":
		default:
			return nil, false
		}
		cs = append(cs, c)
	}
	return cs, true
}

// stopSignal reports exit codes that `docker stop`, Ctrl-C or a kill produce
// (SIGINT, SIGKILL, SIGTERM), which describe how a container was stopped
// rather than a fault.
func stopSignal(code int) bool { return code == 130 || code == 137 || code == 143 }

// finding describes why a container needs attention, or "" when it does not.
// Without declared intent a stopped container may be one nobody needs, so
// only states that record a fault count.
func (c containerState) finding() string {
	var f string
	switch {
	case c.status == "restarting":
		f = "restarting"
	case c.status == "dead":
		f = "dead"
	case c.oomKilled:
		f = "OOM killed"
	case c.status == "running" && c.health == "unhealthy":
		f = "unhealthy"
	case c.status == "exited" && c.exitCode != 0 && !stopSignal(c.exitCode):
		f = fmt.Sprintf("exited with code %d", c.exitCode)
	default:
		return ""
	}
	if c.oomKilled && f != "OOM killed" {
		f += ", OOM killed"
	}
	if c.restarts > 0 {
		f += fmt.Sprintf(", %d restarts", c.restarts)
	}
	return f
}

const (
	inventoryThreshold = "WARN when a container is restarting, dead, OOM-killed, unhealthy or exited with an error code; exits from stop signals (130, 137, 143) are not counted"
	inventoryNextStep  = "Review each container with docker ps -a, docker logs and docker inspect; restart or remove it only after the cause is understood."
)

// dockerInventory checks every container of the local Docker daemon that is
// not configured by name. It lists containers only after the shared Docker
// daemon check confirms that Docker commands reach this host's daemon.
func dockerInventory(ctx context.Context, g *dockerGate, run commandRunner, configured []string) Check {
	name := labelContainers
	d, err := g.wait(ctx)
	if err != nil {
		return interrupted(name, "Container", err)
	}
	switch {
	case d.Status == Pass:
	case d.Reason == reasonUnsupported:
		return result(name, "Container", Pass, "not installed", "The docker command is not installed, so there are no Docker containers to check.")
	case d.Reason == reasonCanceled:
		return canceled(name, "Container", context.Canceled)
	case d.interrupted || d.Reason == reasonTimeout:
		r := result(name, "Container", Unknown, "—", "The Docker daemon did not answer within the per-check deadline; containers were not listed.")
		r.Reason = reasonTimeout
		return r
	case d.Status == Unknown:
		r := result(name, "Container", Unknown, "—", "Docker is installed, but its daemon could not be queried: it may be stopped, or this user may lack access to it. Containers were not listed.")
		r.NextStep = "Check the daemon with systemctl status docker; run as a user in the docker group, or accept the gap. Do not grant privileges solely for this report."
		return r
	default:
		r := result(name, "Container", Unknown, "—", "Not inspected: Docker commands may reach another machine's daemon (DOCKER_HOST, a Docker context or Docker Desktop), so containers were not listed.")
		r.NextStep = d.NextStep
		r.Reason = reasonDependency
		return r
	}
	b, err := run(ctx, "docker", "ps", "--all", "--quiet")
	if ctx.Err() != nil {
		return interrupted(name, "Container", ctx.Err())
	}
	if err != nil {
		return result(name, "Container", Unknown, "—", "Unable to list Docker containers.")
	}
	ids, ok := parseContainerIDs(string(b))
	if !ok {
		return result(name, "Container", Unknown, "—", "Unexpected Docker output.")
	}
	more := 0
	if len(ids) > maxContainers {
		ids, more = ids[:maxContainers], len(ids)-maxContainers
	}
	var all []containerState
	for start := 0; start < len(ids); start += inspectBatch {
		batch := ids[start:min(start+inspectBatch, len(ids))]
		args := append([]string{"inspect", "--type", "container", "--format", inventoryFormat, "--"}, batch...)
		b, err := run(ctx, "docker", args...)
		if ctx.Err() != nil {
			return interrupted(name, "Container", ctx.Err())
		}
		cs, ok := parseInventory(string(b))
		// A container removed after the listing makes inspect exit nonzero
		// while still describing the others.
		if !ok || (err != nil && len(cs) == 0 && len(batch) > 0) || len(cs) > len(batch) {
			return result(name, "Container", Unknown, "—", "Unexpected Docker output.")
		}
		all = append(all, cs...)
	}
	skip := map[string]bool{}
	for _, n := range configured {
		skip[n] = true
	}
	var items []string
	total, running := 0, 0
	for _, c := range all {
		if skip[c.name] {
			continue
		}
		total++
		if c.status == "running" {
			running++
		}
		if f := c.finding(); f != "" {
			items = append(items, c.name+": "+f)
		}
	}
	scope := "on this host"
	if len(configured) > 0 {
		scope = "outside the configured containers"
	}
	var r Check
	switch {
	case total == 0:
		r = result(name, "Container", Pass, "none", fmt.Sprintf("Docker reports no containers %s.", scope))
	case len(items) > 0:
		r = result(name, "Container", Warn, fmt.Sprintf("%d need attention", len(items)), fmt.Sprintf("%d of %d Docker containers %s %s restarting, dead, OOM-killed, unhealthy or exited with an error code. Whether each one matters depends on what the host runs; configure a container under containers to make it a FAIL when it is not running.", len(items), total, scope, plural(len(items), "is", "are")))
		r.Items = capItems(items)
		r.NextStep = inventoryNextStep
	default:
		detail := fmt.Sprintf("None of the %d Docker containers %s is restarting, dead, OOM-killed, unhealthy or exited with an error code.", total, scope)
		if total == 1 {
			detail = fmt.Sprintf("The Docker container %s is not restarting, dead, OOM-killed, unhealthy or exited with an error code.", scope)
		}
		r = result(name, "Container", Pass, fmt.Sprintf("%d running, %d stopped", running, total-running), detail)
	}
	if more > 0 {
		r.Detail += fmt.Sprintf(" %d more were not inspected: at most %d are inspected per run.", more, maxContainers)
	}
	r.Threshold = inventoryThreshold
	return r
}
