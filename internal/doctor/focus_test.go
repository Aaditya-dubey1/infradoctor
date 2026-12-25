package doctor

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

func chk(id, name string, s Status, value string) Check {
	t, _ := checkType(id)
	return Check{ID: id, Name: name, Category: t.Category, Status: s, Value: value}
}

func unknownChk(id, name, reason string) Check {
	c := chk(id, name, Unknown, "—")
	c.Reason = reason
	return c
}

func TestFocus(t *testing.T) {
	for _, tc := range []struct {
		name        string
		checks      []Check
		area        string
		status      Status
		headline    string
		evidence    []string
		uncertainty string
	}{
		{
			name: "a failure outranks more warnings",
			checks: []Check{
				chk(idMemory, labelMemory, Warn, "83.2%"), chk(idOOMKills, labelOOMKills, Warn, "2"), chk(idMemoryPressure, labelMemoryPressure, Warn, "some 24.6%"),
				chk(idHTTP, "Website", Fail, "503 · 9 ms"),
			},
			area: "Endpoints", status: Fail,
			headline: "1 failure in endpoints. Next, 3 warnings in memory.",
			evidence: []string{"FAIL Website: 503 · 9 ms"},
		},
		{
			name:   "more corroborating warnings win among warnings",
			checks: []Check{chk(idCapacity, "/", Warn, "85.0%"), chk(idMemory, labelMemory, Warn, "83.2%"), chk(idSwap, labelSwap, Warn, "88.0%")},
			area:   "Memory", status: Warn,
			headline: "2 warnings in memory. Next, 1 warning in storage.",
			evidence: []string{"WARN Memory utilization: 83.2%", "WARN Swap utilization: 88.0%"},
		},
		{
			name:     "ties go to the area that more often causes the others",
			checks:   []Check{chk(idFailedUnits, labelFailedUnits, Warn, "1 failed"), chk(idCapacity, "/", Warn, "85.0%")},
			area:     "Storage",
			status:   Warn,
			headline: "1 warning in storage. Next, 1 warning in services.",
			evidence: []string{"WARN /: 85.0%"},
		},
		{
			name: "failures lead the evidence, then warnings",
			checks: []Check{
				chk(idIOPressure, labelIOPressure, Warn, "some 30.0%"), chk(idCapacity, "/data", Fail, "97.0%"), chk(idReadOnly, labelReadOnly, Fail, "1 read-only"),
				unknownChk(idInodes, "Inodes /data", reasonTimeout),
			},
			area: "Storage", status: Fail,
			headline:    "2 failures and 1 warning in storage.",
			evidence:    []string{"FAIL /data: 97.0%", "FAIL Read-only filesystems: 1 read-only", "WARN I/O pressure: some 30.0%"},
			uncertainty: "Not established in this area: Inodes /data (timed out).",
		},
		{
			name: "gaps elsewhere are listed, at most three by name",
			checks: []Check{
				chk(idTimeSync, labelTimeSync, Warn, "not synchronized"),
				unknownChk(idCPU, labelCPU, reasonAccess), unknownChk(idUnit, "nginx", reasonUnavailable),
				unknownChk(idContainer, "worker", reasonDependency), unknownChk(idContainer, "queue", reasonDependency),
			},
			area: "Time", status: Warn,
			headline:    "1 warning in time synchronization.",
			evidence:    []string{"WARN Time synchronization: not synchronized"},
			uncertainty: "Not established elsewhere: CPU utilization (access denied), nginx (source unavailable or unexpected), worker (blocked by another check), and 1 more.",
		},
		{
			name:        "running in a container qualifies every other finding",
			checks:      []Check{chk(idEnvironment, environmentLabel, Warn, "container"), chk(idMemory, labelMemory, Fail, "96.0%")},
			area:        "Memory",
			status:      Fail,
			headline:    "1 failure in memory. Next, 1 warning in the execution environment.",
			evidence:    []string{"FAIL Memory utilization: 96.0%"},
			uncertainty: "InfraDoctor ran inside a container, so host-level results may describe the host rather than this container.",
		},
		{
			name: "the rest are summarized after the next area",
			checks: []Check{
				chk(idCapacity, "/data", Fail, "97.0%"), unknownChk(idInodes, "Inodes /data", reasonTimeout),
				chk(idMemory, labelMemory, Warn, "83.2%"), chk(idOOMKills, labelOOMKills, Warn, "2"),
				chk(idHTTP, "Website", Warn, "302 · 4 ms"), chk(idFailedUnits, labelFailedUnits, Warn, "1 failed"),
				unknownChk(idCPU, labelCPU, reasonAccess),
			},
			area: "Storage", status: Fail,
			headline:    "1 failure in storage. Next, 2 warnings in memory; then 2 more findings in 2 other areas.",
			evidence:    []string{"FAIL /data: 97.0%"},
			uncertainty: "Not established in this area: Inodes /data (timed out). 1 more check elsewhere; see coverage.",
		},
		{
			name:     "only gaps",
			checks:   []Check{chk(idCPU, labelCPU, Pass, "3.0%"), unknownChk(idMemoryPressure, labelMemoryPressure, reasonUnsupported)},
			area:     "Coverage",
			status:   Unknown,
			headline: "Nothing failed, but 1 check could not be established. Close those gaps before calling this host healthy.",
			evidence: []string{"Memory pressure: not established (not supported on this system)"},
		},
		{
			name:     "reports without IDs fall back to labels and categories",
			checks:   []Check{{Name: labelMemory, Category: "Host", Status: Warn, Value: "90.0%"}, {Name: "api", Category: "HTTP", Status: Warn, Value: "302 · 4 ms"}, {Name: "db", Category: "Network", Status: Warn, Value: "refused"}},
			area:     "Endpoints",
			status:   Warn,
			headline: "2 warnings in endpoints. Next, 1 warning in memory.",
			evidence: []string{"WARN api: 302 · 4 ms", "WARN db: refused"},
		},
	} {
		f := focus(tc.checks)
		if f == nil {
			t.Errorf("%s: no focus", tc.name)
			continue
		}
		if f.Area != tc.area || f.Status != tc.status || f.Headline != tc.headline || !reflect.DeepEqual(f.Evidence, tc.evidence) || f.Uncertainty != tc.uncertainty {
			t.Errorf("%s:\n got %+v\nwant area=%s status=%s headline=%q evidence=%q uncertainty=%q", tc.name, *f, tc.area, tc.status, tc.headline, tc.evidence, tc.uncertainty)
		}
	}
	if f := focus([]Check{chk(idCPU, labelCPU, Pass, "3.0%")}); f != nil {
		t.Errorf("all passing should have no focus: %+v", f)
	}
	var many []Check
	for i := 0; i < maxEvidence+3; i++ {
		many = append(many, chk(idCapacity, "/m"+strings.Repeat("x", i), Warn, "85.0%"))
	}
	if f := focus(many); len(f.Evidence) != maxEvidence || !strings.HasPrefix(f.Headline, "8 warnings") {
		t.Errorf("evidence not capped: %+v", f)
	}
}

func TestFocusAreasCoverEveryCheckType(t *testing.T) {
	seen := map[string]bool{}
	for _, a := range focusAreas {
		for _, id := range a.ids {
			if _, ok := checkType(id); !ok || seen[id] {
				t.Errorf("area %s lists unknown or repeated ID %q", a.name, id)
			}
			seen[id] = true
		}
	}
	for _, ct := range CheckTypes() {
		if !seen[ct.ID] {
			t.Errorf("check type %s belongs to no focus area", ct.ID)
		}
	}
}

func TestUnknownReasons(t *testing.T) {
	checks := []Check{
		chk(idCPU, labelCPU, Pass, "3.0%"),
		{ID: idMemory, Name: labelMemory, Category: "Host", Status: Pass, Value: "1.0%", Reason: reasonAccess},
		unknownChk(idSwap, labelSwap, ""),
		unknownChk(idTaint, labelTaint, reasonAccess),
		unknownChk(idFileHandles, labelFileHandles, reasonAccess),
	}
	r := Report{Checks: checks}
	r.finalize()
	if checks[1].Reason != reasonAccess || checks[2].Reason != "" {
		t.Fatal("finalize mutated the caller's checks")
	}
	if r.Checks[1].Reason != "" || r.Checks[2].Reason != reasonUnavailable {
		t.Errorf("reasons not normalized: %+v", r.Checks)
	}
	if !reflect.DeepEqual(r.UnknownReasons, map[string]int{reasonAccess: 2, reasonUnavailable: 1}) {
		t.Errorf("unknown reasons: %v", r.UnknownReasons)
	}
	want := "2 of 5 checks established a state; 3 not established: 2 access denied, 1 source unavailable or unexpected."
	if got := coverageSummary(r); got != want {
		t.Errorf("coverage summary:\n got %q\nwant %q", got, want)
	}
	for _, l := range reasonLabels {
		if reasonLabel(l.reason) != l.label || l.label == "" {
			t.Errorf("reason %q has no label", l.reason)
		}
	}
	full := Report{Checks: []Check{chk(idCPU, labelCPU, Pass, "3.0%")}}
	full.finalize()
	if full.UnknownReasons != nil || coverageSummary(full) != "All 1 checks established a state." || full.Focus != nil {
		t.Errorf("complete coverage: %+v %q", full, coverageSummary(full))
	}
}

func TestFocusAndCoverageRendering(t *testing.T) {
	r, err := DemoReport()
	if err != nil {
		t.Fatal(err)
	}
	if r.Focus == nil || r.Focus.Area != "Storage" || r.Focus.Status != Fail {
		t.Fatalf("demo focus: %+v", r.Focus)
	}
	var text, html bytes.Buffer
	if err := WriteReport(&text, r, "text"); err != nil {
		t.Fatal(err)
	}
	if err := WriteReport(&html, r, "html"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Start here: 1 failure in storage. Next, 3 warnings in memory; then 2 more findings in 2 other areas.", "Evidence: FAIL /var/lib: 97.1%", "Uncertainty: Not established elsewhere: worker", "Coverage: 29 of 30 checks established a state", "Not established: source unavailable or unexpected"} {
		if !strings.Contains(text.String(), want) {
			t.Errorf("text report lacks %q", want)
		}
	}
	for _, want := range []string{"Start here · Storage", "1 failure in storage.", "29 of 30 checks established a state", "1 · source unavailable or unexpected"} {
		if !strings.Contains(html.String(), want) {
			t.Errorf("HTML report lacks %q", want)
		}
	}
	// Focus is rebuilt after redaction, so it names only redacted labels.
	i := checkIndex(t, r, idCapacity)
	for ; r.Checks[i].Status != Fail; i++ {
	}
	r.Checks[i].Name = "/private/failing"
	for j := range r.Checks {
		if r.Checks[j].Name == "worker" {
			r.Checks[j].Name = "private-worker"
		}
	}
	r.finalize()
	if !strings.Contains(strings.Join(r.Focus.Evidence, " "), "/private/failing") {
		t.Fatalf("fixture did not reach focus: %+v", r.Focus)
	}
	safe := RedactLabels(r)
	for _, format := range []string{"text", "json", "html"} {
		var b bytes.Buffer
		if err := WriteReport(&b, safe, format); err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{"/private/failing", "private-worker"} {
			if strings.Contains(b.String(), secret) {
				t.Errorf("%s focus or coverage leaked %q", format, secret)
			}
		}
	}
}
