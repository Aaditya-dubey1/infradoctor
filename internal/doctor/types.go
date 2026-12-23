// Package doctor performs read-only health checks and renders diagnostic reports.
package doctor

import "time"

type Status string

const (
	Pass          Status = "PASS"
	Warn          Status = "WARN"
	Fail          Status = "FAIL"
	Unknown       Status = "UNKNOWN"
	SchemaVersion        = "1.2"
)

// Measure is the machine-readable form of a utilization observation.
type Measure struct {
	Value  float64 `json:"value"`
	Unit   string  `json:"unit"`
	WarnAt float64 `json:"warn_at"`
	FailAt float64 `json:"fail_at"`
}

type Check struct {
	// ID names the check type (see CheckTypes). Checks created from configured
	// items share an ID; ID and Name together identify one result.
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Category   string   `json:"category"`
	Status     Status   `json:"status"`
	Value      string   `json:"value"`
	Measure    *Measure `json:"measure,omitempty"`
	Detail     string   `json:"detail"`
	Threshold  string   `json:"threshold,omitempty"`
	NextStep   string   `json:"next_step"`
	DurationMS int64    `json:"duration_ms"`
	// Items lists what an automatic check found, such as failed unit names.
	// Redaction removes it, because discovered names can be private.
	Items []string `json:"items,omitempty"`
	// Reason says why an UNKNOWN result was not established; it is empty for
	// every other status. See reasonLabels.
	Reason string `json:"reason,omitempty"`

	// interrupted marks a result produced because the check's context ended,
	// rather than a completed observation. It is never serialized.
	interrupted bool
}

type Report struct {
	SchemaVersion string         `json:"schema_version"`
	Host          string         `json:"host"`
	CapturedAt    time.Time      `json:"captured_at"`
	DurationMS    int64          `json:"duration_ms"`
	Demo          bool           `json:"demo"`
	Redacted      bool           `json:"redacted"`
	Summary       string         `json:"summary"`
	StatusCounts  map[Status]int `json:"status_counts"`
	// UnknownReasons counts UNKNOWN results by reason: the coverage gaps.
	UnknownReasons map[string]int `json:"unknown_reasons,omitempty"`
	// Focus says where to start: see focus.go. It is absent when every check passed.
	Focus  *Focus  `json:"focus,omitempty"`
	Checks []Check `json:"checks"`
}

// Reasons an UNKNOWN result was not established.
const (
	reasonUnsupported = "unsupported" // the system lacks the interface or tool
	reasonAccess      = "access"      // permission denied
	reasonTimeout     = "timeout"     // the per-check or run deadline passed
	reasonCanceled    = "canceled"    // the run was interrupted
	reasonDependency  = "dependency"  // a prerequisite check did not pass
	reasonInternal    = "internal"    // an InfraDoctor defect
	reasonUnavailable = "unavailable" // the source failed or gave unexpected data
)

// reasonLabels lists the reasons in display order with their wording.
var reasonLabels = []struct{ reason, label string }{
	{reasonAccess, "access denied"},
	{reasonUnsupported, "not supported on this system"},
	{reasonTimeout, "timed out"},
	{reasonDependency, "blocked by another check"},
	{reasonUnavailable, "source unavailable or unexpected"},
	{reasonCanceled, "run canceled"},
	{reasonInternal, "internal error"},
}

func reasonLabel(reason string) string {
	for _, l := range reasonLabels {
		if l.reason == reason {
			return l.label
		}
	}
	return reason
}

func result(name, category string, status Status, value, detail string) Check {
	c := Check{Name: name, Category: category, Status: status, Value: value, Detail: detail}
	if status == Pass {
		c.NextStep = "No action indicated by this check; correlate with application behavior."
		return c
	}
	switch category {
	case "Host":
		c.NextStep = "Review host metrics over time and running workloads before making changes."
	case "Storage":
		c.NextStep = "Review filesystem capacity with df and identify growth; do not delete data without review."
	case "Network":
		c.NextStep = "Confirm the configured target, listener, DNS and network access from this host."
	case "HTTP":
		c.NextStep = "Confirm the health URL, TLS trust and application logs; do not disable certificate verification."
	case "Service":
		c.NextStep = "Confirm unit name, systemd availability and existing permissions; review unit logs."
	case "Container":
		c.NextStep = "Confirm container name, Docker availability and existing access; review health output locally."
	}
	return c
}

func (r Report) Counts() map[Status]int {
	m := map[Status]int{Pass: 0, Warn: 0, Fail: 0, Unknown: 0}
	for _, c := range r.Checks {
		m[c.Status]++
	}
	return m
}

func (r *Report) finalize() {
	r.SchemaVersion = SchemaVersion
	r.CapturedAt = r.CapturedAt.UTC()
	// Copy before normalizing: the caller may still hold the original slice.
	r.Checks = append([]Check(nil), r.Checks...)
	r.UnknownReasons = nil
	for i := range r.Checks {
		c := &r.Checks[i]
		if c.Status != Unknown {
			c.Reason = ""
			continue
		}
		if c.Reason == "" {
			c.Reason = reasonUnavailable
		}
		if r.UnknownReasons == nil {
			r.UnknownReasons = map[string]int{}
		}
		r.UnknownReasons[c.Reason]++
	}
	r.StatusCounts = r.Counts()
	r.Focus = focus(r.Checks)
	switch {
	case r.StatusCounts[Fail] > 0:
		r.Summary = "Failures detected. Review findings and unknown checks before deciding on action."
	case r.StatusCounts[Warn] > 0 || r.StatusCounts[Unknown] > 0:
		r.Summary = "Review required. Warnings or unknown checks prevent a complete assessment."
	default:
		r.Summary = "All configured checks passed. This is a point-in-time observation, not a guarantee of system health."
	}
}

// Findings returns the checks that need attention, most severe first:
// FAIL, then WARN, then UNKNOWN, each in report order.
func (r Report) Findings() []Check {
	var out []Check
	for _, s := range []Status{Fail, Warn, Unknown} {
		for _, c := range r.Checks {
			if c.Status == s {
				out = append(out, c)
			}
		}
	}
	return out
}

// ExitCode applies the CLI's validated fail-on policy. UNKNOWN triggers warn only.
func (r Report) ExitCode(policy string) int {
	m := r.Counts()
	if policy == "none" {
		return 0
	}
	if m[Fail] > 0 {
		return 2
	}
	if policy == "warn" && (m[Warn] > 0 || m[Unknown] > 0) {
		return 1
	}
	return 0
}
