package doctor

import (
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
)

//go:embed report.html examples.json
var assets embed.FS

func DemoReport() (Report, error) {
	var r Report
	b, err := assets.ReadFile("examples.json")
	if err != nil {
		return r, err
	}
	if err = json.Unmarshal(b, &r); err != nil {
		return r, err
	}
	r.finalize()
	return r, nil
}

// RedactLabels returns a copy with the hostname and configured check labels
// replaced. Generated values and interpretations are retained. This is not a
// general-purpose scrubber for arbitrary free text or manually edited reports.
func RedactLabels(r Report) Report {
	r.Host = "redacted-host"
	r.Redacted = true
	r.Checks = append([]Check(nil), r.Checks...)
	counts := map[string]int{}
	for i := range r.Checks {
		c := &r.Checks[i]
		// Discovered names (failed units, mount points, arrays) can be private.
		c.Items = nil
		if !keepsLabel(*c) {
			counts[c.Category]++
			c.Name = fmt.Sprintf("%s check %d", c.Category, counts[c.Category])
		}
	}
	r.finalize()
	return r
}

// keepsLabel reports whether a check has a fixed built-in label that reveals
// nothing configured. Reports without IDs (schema 1.1) fall back to the rule
// of that version: Host checks and the Docker daemon keep their labels.
func keepsLabel(c Check) bool {
	if t, ok := checkType(c.ID); ok {
		return t.Label != ""
	}
	return c.Category == "Host" || c.Name == dockerDaemonLabel
}

// reasonCount is one row of the coverage view.
type reasonCount struct {
	Reason, Label string
	Count         int
	Names         []string
}

// coverage groups UNKNOWN results by reason, in reasonLabels order.
func coverage(r Report) []reasonCount {
	var out []reasonCount
	for _, l := range reasonLabels {
		rc := reasonCount{Reason: l.reason, Label: l.label}
		for _, c := range r.Checks {
			if c.Status == Unknown && c.Reason == l.reason {
				rc.Count++
				rc.Names = append(rc.Names, c.Name)
			}
		}
		if rc.Count > 0 {
			out = append(out, rc)
		}
	}
	return out
}

// coverageSummary is the one-line coverage statement shared by text and HTML.
func coverageSummary(r Report) string {
	total, unknown := len(r.Checks), r.Counts()[Unknown]
	if unknown == 0 {
		return fmt.Sprintf("All %d checks established a state.", total)
	}
	var parts []string
	for _, rc := range coverage(r) {
		parts = append(parts, fmt.Sprintf("%d %s", rc.Count, rc.Label))
	}
	return fmt.Sprintf("%d of %d checks established a state; %d not established: %s.", total-unknown, total, unknown, strings.Join(parts, ", "))
}

type verdict struct {
	Status Status
	Title  string
}

// clampPercent bounds a value for CSS geometry; the displayed number is unchanged.
func clampPercent(v float64) float64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	return math.Min(v, 100)
}

// htmlFuncs return only values computed from numbers or fixed strings; every
// report string is still escaped by html/template.
var htmlFuncs = template.FuncMap{
	"date":            func(t time.Time) string { return t.UTC().Format("02 Jan 2006 · 15:04 UTC") },
	"count":           func(r Report, s string) int { return r.Counts()[Status(s)] },
	"findings":        func(r Report) []Check { return r.Findings() },
	"coverage":        coverage,
	"coverageSummary": coverageSummary,
	"reasonLabel":     reasonLabel,
	"verdict": func(r Report) verdict {
		m := r.Counts()
		switch {
		case m[Fail] > 0:
			return verdict{Fail, "Action required"}
		case m[Warn] > 0 || m[Unknown] > 0:
			return verdict{Warn, "Review required"}
		default:
			return verdict{Pass, "No issues found"}
		}
	},
	"num": func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) },
	"width": func(v float64) template.CSS {
		return template.CSS("width:" + strconv.FormatFloat(clampPercent(v), 'f', 1, 64) + "%")
	},
	"left": func(v float64) template.CSS {
		return template.CSS("left:" + strconv.FormatFloat(clampPercent(v), 'f', 1, 64) + "%")
	},
	"plural": func(n int, one, many string) string {
		if n == 1 {
			return one
		}
		return many
	},
}

func WriteReport(w io.Writer, r Report, format string) error {
	r.finalize()
	switch format {
	case "json":
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(r)
	case "text":
		if _, err := fmt.Fprintf(w, "InfraDoctor | %s | %s\n", r.Host, r.CapturedAt.Format(time.RFC3339)); err != nil {
			return err
		}
		if r.Demo {
			if _, err := fmt.Fprintln(w, "DEMO — synthetic results, not an actual audit"); err != nil {
				return err
			}
		}
		if r.Redacted {
			if _, err := fmt.Fprintln(w, "REDACTED — hostname and configured labels replaced; review observations before sharing."); err != nil {
				return err
			}
		}
		if _, err := fmt.Fprintf(w, "%s\nCapture: %d ms | PASS %d | WARN %d | FAIL %d | UNKNOWN %d\n", r.Summary, r.DurationMS, r.StatusCounts[Pass], r.StatusCounts[Warn], r.StatusCounts[Fail], r.StatusCounts[Unknown]); err != nil {
			return err
		}
		if f := r.Focus; f != nil {
			if _, err := fmt.Fprintf(w, "Start here: %s\n  Evidence: %s\n", f.Headline, strings.Join(f.Evidence, "; ")); err != nil {
				return err
			}
			if f.Uncertainty != "" {
				if _, err := fmt.Fprintf(w, "  Uncertainty: %s\n", f.Uncertainty); err != nil {
					return err
				}
			}
		}
		if _, err := fmt.Fprintf(w, "Coverage: %s\n", coverageSummary(r)); err != nil {
			return err
		}
		for _, c := range r.Checks {
			if _, err := fmt.Fprintf(w, "%-7s %-12s %-24s %s — %s [%d ms]\n", c.Status, c.Category, c.Name, c.Value, c.Detail, c.DurationMS); err != nil {
				return err
			}
			if len(c.Items) > 0 {
				if _, err := fmt.Fprintf(w, "  Found: %s\n", strings.Join(c.Items, ", ")); err != nil {
					return err
				}
			}
			if c.Reason != "" {
				if _, err := fmt.Fprintf(w, "  Not established: %s\n", reasonLabel(c.Reason)); err != nil {
					return err
				}
			}
			if c.Threshold != "" {
				if _, err := fmt.Fprintf(w, "  Threshold: %s\n", c.Threshold); err != nil {
					return err
				}
			}
			if _, err := fmt.Fprintf(w, "  Next: %s\n", c.NextStep); err != nil {
				return err
			}
		}
		return nil
	case "html":
		t, err := template.New("report.html").Funcs(htmlFuncs).ParseFS(assets, "report.html")
		if err != nil {
			return err
		}
		return t.ExecuteTemplate(w, "report.html", r)
	default:
		return fmt.Errorf("unsupported report format: %q", format)
	}
}
