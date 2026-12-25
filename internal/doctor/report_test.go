package doctor

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("fixture write failed") }

func TestReportSchemaAndRedaction(t *testing.T) {
	r, err := DemoReport()
	if err != nil {
		t.Fatal(err)
	}
	r.Host = "private-host"
	mount, database, units := checkIndex(t, r, idCapacity), checkIndex(t, r, idTCP), checkIndex(t, r, idFailedUnits)
	r.Checks[mount].Name = "/private/mount"
	r.Checks[database].Name = "private-database"
	r.Checks[units].Items = []string{"private-unit.service"}
	safe := RedactLabels(r)
	if r.Host != "private-host" || r.Checks[mount].Name != "/private/mount" || len(r.Checks[units].Items) != 1 {
		t.Fatal("redaction mutated original report")
	}
	if !safe.Redacted || !safe.Demo || safe.Counts()[Fail] != 1 || safe.Counts()[Warn] != 5 {
		t.Fatalf("redaction changed findings: %+v", safe)
	}
	for i, c := range safe.Checks {
		if c.ID != r.Checks[i].ID || c.Items != nil {
			t.Errorf("redacted check %d kept items or lost its ID: %+v", i, c)
		}
		if builtInLabel(r.Checks[i].Name) && c.Name != r.Checks[i].Name {
			t.Errorf("redaction renamed built-in check %q to %q", r.Checks[i].Name, c.Name)
		}
	}
	for _, format := range []string{"text", "json", "html"} {
		var b bytes.Buffer
		if err := WriteReport(&b, safe, format); err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{"private-host", "/private/mount", "private-database", "private-unit.service"} {
			if strings.Contains(b.String(), secret) {
				t.Errorf("%s leaked %q", format, secret)
			}
		}
		if err := WriteReport(failingWriter{}, safe, format); err == nil {
			t.Errorf("%s swallowed write error", format)
		}
	}
	var b bytes.Buffer
	if err := WriteReport(&b, r, "json"); err != nil {
		t.Fatal(err)
	}
	var parsed Report
	if err := json.Unmarshal(b.Bytes(), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.SchemaVersion != SchemaVersion || parsed.Summary == "" || parsed.StatusCounts[Fail] != 1 {
		t.Fatalf("missing schema metadata: %+v", parsed)
	}
	if err := WriteReport(&b, r, "unsupported"); err == nil {
		t.Fatal("unsupported format accepted")
	}
}

func TestEveryDynamicHTMLFieldEscaped(t *testing.T) {
	payload := `<script>alert("x")</script>`
	r := Report{Host: payload, Checks: []Check{{Name: payload, Category: payload, Status: Unknown, Value: payload, Detail: payload, Threshold: payload, NextStep: payload}}}
	var b bytes.Buffer
	if err := WriteReport(&b, r, "html"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.String(), payload) || !strings.Contains(b.String(), "&lt;script&gt;") {
		t.Fatal("dynamic HTML not escaped")
	}
}

func TestAllExitPolicies(t *testing.T) {
	for _, v := range []struct {
		status           Status
		none, fail, warn int
	}{{Pass, 0, 0, 0}, {Warn, 0, 0, 1}, {Unknown, 0, 0, 1}, {Fail, 0, 2, 2}} {
		r := Report{Checks: []Check{{Status: v.status}}}
		r.finalize()
		if r.ExitCode("none") != v.none || r.ExitCode("fail") != v.fail || r.ExitCode("warn") != v.warn {
			t.Errorf("exit policy: %s", v.status)
		}
		if r.Summary == "" || r.StatusCounts[v.status] != 1 {
			t.Errorf("summary: %+v", r)
		}
	}
}

func TestCommittedSamplesMatchGoRenderer(t *testing.T) {
	r, err := DemoReport()
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"html", "json"} {
		var rendered bytes.Buffer
		if err := WriteReport(&rendered, r, format); err != nil {
			t.Fatal(err)
		}
		committed, err := os.ReadFile(filepath.Join("..", "..", "examples", "demo-report."+format))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(committed, rendered.Bytes()) {
			t.Errorf("stale synthetic %s; regenerate with scripts/render-demo.sh or scripts/render-demo.ps1", format)
		}
	}
}
