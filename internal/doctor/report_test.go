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
	r.Checks[4].Name = "/private/mount"
	r.Checks[6].Name = "private-database"
	safe := RedactLabels(r)
	if r.Host != "private-host" || r.Checks[4].Name != "/private/mount" {
		t.Fatal("redaction mutated original report")
	}
	if !safe.Redacted || !safe.Demo || safe.Counts()[Fail] != 1 {
		t.Fatalf("redaction changed findings: %+v", safe)
	}
	for _, format := range []string{"text", "json", "html"} {
		var b bytes.Buffer
		if err := WriteReport(&b, safe, format); err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{"private-host", "/private/mount", "private-database"} {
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
