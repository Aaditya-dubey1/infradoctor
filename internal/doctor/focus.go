package doctor

import (
	"fmt"
	"sort"
	"strings"
)

// Focus is the report's "start here" pointer: the area whose findings are most
// severe, the evidence behind it and the biggest gap in what was established.
// It is derived only from the results in the report; it does not guess causes.
type Focus struct {
	Area        string   `json:"area"`
	Status      Status   `json:"status"`
	Headline    string   `json:"headline"`
	Evidence    []string `json:"evidence"`
	Uncertainty string   `json:"uncertainty,omitempty"`
}

// focusAreas groups check IDs into areas an operator investigates together.
// Order breaks ties: when two areas have equally severe findings, the earlier
// one is named first, because its faults more often cause the later ones.
var focusAreas = []struct {
	name, phrase string
	ids          []string
}{
	{"Storage", "storage", []string{idCapacity, idInodes, idLocalFS, idReadOnly, idRAID, idIOPressure}},
	{"Memory", "memory", []string{idMemory, idSwap, idOOMKills, idMemoryPressure}},
	{"CPU", "CPU", []string{idCPU, idCPUPressure, idLoad}},
	{"Kernel", "the kernel", []string{idTaint, idReboot}},
	{"System limits", "system limits", []string{idFileHandles, idConntrack}},
	{"Time", "time synchronization", []string{idTimeSync}},
	{"Services", "services", []string{idFailedUnits, idUnit}},
	{"Containers", "containers", []string{idDocker, idContainer, idInventory}},
	{"Endpoints", "endpoints", []string{idTCP, idHTTP}},
	{"Environment", "the execution environment", []string{idEnvironment}},
}

// areaOf returns the index of a check's area. Reports without IDs (schema
// 1.1) fall back to the category.
func areaOf(c Check) int {
	id := c.ID
	for _, t := range checkTypes {
		if id == "" && t.Label != "" && t.Label == c.Name {
			id = t.ID
		}
	}
	for i, a := range focusAreas {
		for _, aid := range a.ids {
			if aid == id {
				return i
			}
		}
	}
	name := map[string]string{"Storage": "Storage", "Service": "Services", "Container": "Containers", "Network": "Endpoints", "HTTP": "Endpoints"}[c.Category]
	for i, a := range focusAreas {
		if a.name == name {
			return i
		}
	}
	return len(focusAreas) - 1
}

const maxEvidence = 5

func evidence(c Check) string {
	if c.Status == Unknown {
		return fmt.Sprintf("%s: not established (%s)", c.Name, reasonLabel(c.Reason))
	}
	return fmt.Sprintf("%s %s: %s", c.Status, c.Name, c.Value)
}

func countPhrase(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// areaCounts is "1 failure and 2 warnings", omitting a zero count.
func areaCounts(fail, warn int) string {
	var parts []string
	if fail > 0 {
		parts = append(parts, countPhrase(fail, "failure", "failures"))
	}
	if warn > 0 {
		parts = append(parts, countPhrase(warn, "warning", "warnings"))
	}
	return strings.Join(parts, " and ")
}

// notEstablished lists up to three UNKNOWN checks with their reasons.
func notEstablished(checks []Check) string {
	var names []string
	for i, c := range checks {
		if i == 3 {
			names = append(names, fmt.Sprintf("and %d more", len(checks)-3))
			break
		}
		names = append(names, fmt.Sprintf("%s (%s)", c.Name, reasonLabel(c.Reason)))
	}
	return strings.Join(names, ", ")
}

// focus picks where to start. Areas are ranked by failures, then warnings,
// then the order of focusAreas. UNKNOWN results never make an area the focus
// while any area has findings; they are reported as uncertainty instead.
func focus(checks []Check) *Focus {
	type area struct {
		fail, warn int
		findings   []Check
		unknown    []Check
	}
	areas := make([]area, len(focusAreas))
	var unknown []Check
	environmentWarn := false
	for _, c := range checks {
		a := &areas[areaOf(c)]
		switch c.Status {
		case Fail:
			a.fail++
			a.findings = append(a.findings, c)
		case Warn:
			a.warn++
			a.findings = append(a.findings, c)
			if c.ID == idEnvironment {
				environmentWarn = true
			}
		case Unknown:
			a.unknown = append(a.unknown, c)
			unknown = append(unknown, c)
		}
	}
	// Rank areas with findings; a stable sort keeps focusAreas order on ties.
	var ranked []int
	for i, a := range areas {
		if a.fail+a.warn > 0 {
			ranked = append(ranked, i)
		}
	}
	sort.SliceStable(ranked, func(x, y int) bool {
		a, b := areas[ranked[x]], areas[ranked[y]]
		return a.fail > b.fail || (a.fail == b.fail && a.warn > b.warn)
	})
	if len(ranked) == 0 {
		if len(unknown) == 0 {
			return nil
		}
		f := &Focus{
			Area:     "Coverage",
			Status:   Unknown,
			Headline: fmt.Sprintf("Nothing failed, but %s could not be established. Close those gaps before calling this host healthy.", countPhrase(len(unknown), "check", "checks")),
		}
		for i, c := range unknown {
			if i == maxEvidence {
				break
			}
			f.Evidence = append(f.Evidence, evidence(c))
		}
		return f
	}
	best := ranked[0]
	a := areas[best]
	f := &Focus{Area: focusAreas[best].name, Status: Warn}
	if a.fail > 0 {
		f.Status = Fail
	}
	f.Headline = areaCounts(a.fail, a.warn) + " in " + focusAreas[best].phrase + "."
	if len(ranked) > 1 {
		next := areas[ranked[1]]
		f.Headline += " Next, " + areaCounts(next.fail, next.warn) + " in " + focusAreas[ranked[1]].phrase
		rest := 0
		for _, i := range ranked[2:] {
			rest += areas[i].fail + areas[i].warn
		}
		if rest > 0 {
			f.Headline += fmt.Sprintf("; then %s in %s", countPhrase(rest, "more finding", "more findings"), countPhrase(len(ranked)-2, "other area", "other areas"))
		}
		f.Headline += "."
	}
	// Failures first, then warnings, each in report order.
	for _, s := range []Status{Fail, Warn} {
		for _, c := range a.findings {
			if c.Status == s && len(f.Evidence) < maxEvidence {
				f.Evidence = append(f.Evidence, evidence(c))
			}
		}
	}
	var gaps []string
	if environmentWarn && focusAreas[best].name != "Environment" {
		gaps = append(gaps, "InfraDoctor ran inside a container, so host-level results may describe the host rather than this container.")
	}
	switch {
	case len(a.unknown) > 0:
		gap := "Not established in this area: " + notEstablished(a.unknown) + "."
		if extra := len(unknown) - len(a.unknown); extra > 0 {
			gap += " " + countPhrase(extra, "more check", "more checks") + " elsewhere; see coverage."
		}
		gaps = append(gaps, gap)
	case len(unknown) > 0:
		gaps = append(gaps, "Not established elsewhere: "+notEstablished(unknown)+".")
	}
	f.Uncertainty = strings.Join(gaps, " ")
	return f
}
