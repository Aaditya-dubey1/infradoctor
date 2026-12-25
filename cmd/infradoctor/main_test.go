package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDemoCLI(t *testing.T) {
	var out, err bytes.Buffer
	if code := run([]string{"-demo", "-format", "json"}, &out, &err); code != 0 || !strings.Contains(out.String(), `"demo": true`) {
		t.Fatalf("code=%d out=%s err=%s", code, out.String(), err.String())
	}
}
func TestFailPolicy(t *testing.T) {
	var out, err bytes.Buffer
	if code := run([]string{"-demo", "-fail-on", "fail"}, &out, &err); code != 2 {
		t.Fatalf("got %d", code)
	}
}

func TestCLIArguments(t *testing.T) {
	for _, args := range [][]string{
		{"--help"}, {"--version"}, {"--check-config"},
	} {
		var out, stderr bytes.Buffer
		if code := run(args, &out, &stderr); code != 0 {
			t.Errorf("%v: code=%d err=%s", args, code, stderr.String())
		}
	}
	for _, args := range [][]string{
		{"--unknown"}, {"positional"}, {"--format", "xml"}, {"--fail-on", "invalid"},
		{"--run-timeout", "-1s"}, {"--run-timeout", "2h"}, {"--demo", "--config", "missing.json"},
		{"--demo", "--check-config"}, {"--check-config", "--out", "report.json"}, {"--version", "--demo"},
	} {
		var out, stderr bytes.Buffer
		if code := run(args, &out, &stderr); code != 64 {
			t.Errorf("%v: code=%d", args, code)
		}
	}
}

func TestListChecks(t *testing.T) {
	var out, stderr bytes.Buffer
	if code := run([]string{"--list-checks"}, &out, &stderr); code != 0 {
		t.Fatalf("code=%d err=%s", code, stderr.String())
	}
	for _, want := range []string{"ID", "host.cpu", "storage.raid", "service.failed_units", "container.state", "docker group", "disable"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("check list lacks %q:\n%s", want, out.String())
		}
	}
	for _, args := range [][]string{{"--list-checks", "--demo"}, {"--list-checks", "--format", "json"}, {"--list-checks", "--check-config"}} {
		if code := run(args, &out, &stderr); code != 64 {
			t.Errorf("%v: code=%d", args, code)
		}
	}
	if code := run([]string{"--list-checks"}, brokenWriter{}, &stderr); code != 74 {
		t.Errorf("broken output: code=%d", code)
	}
}

func TestConfigOnlyDoesNotRunChecks(t *testing.T) {
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer s.Close()
	p := filepath.Join(t.TempDir(), "config.json")
	body, _ := json.Marshal(map[string]any{"http": []map[string]string{{"name": "health", "target": s.URL}}, "services": []string{"does-not-exist.service"}})
	if err := os.WriteFile(p, body, 0600); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	if code := run([]string{"--config", p, "--check-config"}, &out, &stderr); code != 0 || hits.Load() != 0 || !strings.Contains(out.String(), "No checks executed") {
		t.Fatalf("code=%d hits=%d out=%s err=%s", code, hits.Load(), out.String(), stderr.String())
	}
	if err := os.WriteFile(p, []byte(`{"workers":0}`), 0600); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"--config", p}, &out, &stderr); code != 64 {
		t.Fatalf("invalid config code=%d", code)
	}
}

func TestExclusiveOutputAndRedaction(t *testing.T) {
	p := filepath.Join(t.TempDir(), "report.json")
	var out, stderr bytes.Buffer
	args := []string{"--demo", "--redact", "--format", "json", "--out", p}
	if code := run(args, &out, &stderr); code != 0 {
		t.Fatalf("code=%d err=%s", code, stderr.String())
	}
	first, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(first, []byte(`"redacted": true`)) || bytes.Contains(first, []byte("demo-node-01")) {
		t.Fatalf("redaction missing: %s", first)
	}
	if code := run(args, &out, &stderr); code != 74 {
		t.Fatalf("overwrite code=%d", code)
	}
	second, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, second) {
		t.Fatal("existing output changed")
	}
}

func TestExistingOutputRefusedBeforeChecks(t *testing.T) {
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer s.Close()
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.json")
	body, _ := json.Marshal(map[string]any{"http": []map[string]string{{"name": "health", "target": s.URL}}})
	if err := os.WriteFile(cfg, body, 0600); err != nil {
		t.Fatal(err)
	}
	existing := filepath.Join(dir, "report.json")
	if err := os.WriteFile(existing, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	if code := run([]string{"--config", cfg, "--format", "json", "--out", existing}, &out, &stderr); code != 74 || hits.Load() != 0 {
		t.Fatalf("code=%d hits=%d err=%s", code, hits.Load(), stderr.String())
	}
	if b, _ := os.ReadFile(existing); string(b) != "keep" {
		t.Fatalf("existing output changed: %q", b)
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errors.New("fixture failure") }

func TestOutputFailure(t *testing.T) {
	for _, args := range [][]string{{"--demo"}, {"--version"}, {"--check-config"}} {
		var stderr bytes.Buffer
		if code := run(args, brokenWriter{}, &stderr); code != 74 {
			t.Errorf("%v: code=%d", args, code)
		}
	}
}

func TestRunDeadlineIsUnknown(t *testing.T) {
	var out, stderr bytes.Buffer
	code := run([]string{"--run-timeout", "1ns", "--redact", "--format", "json", "--fail-on", "warn"}, &out, &stderr)
	// The 18 automatic checks, plus capacity and inodes for /.
	if code != 1 || !strings.Contains(out.String(), `"UNKNOWN": 20`) {
		t.Fatalf("deadline code=%d out=%s err=%s", code, out.String(), stderr.String())
	}
}

// HTML and JSON files come from one collection: the endpoint is contacted once
// and both files carry the same capture time.
func TestHTMLAndJSONShareOneCapture(t *testing.T) {
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer s.Close()
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.json")
	body, _ := json.Marshal(map[string]any{"mounts": []string{}, "http": []map[string]string{{"name": "health", "target": s.URL}}})
	if err := os.WriteFile(cfg, body, 0600); err != nil {
		t.Fatal(err)
	}
	htmlPath, jsonPath := filepath.Join(dir, "report.html"), filepath.Join(dir, "report.json")
	var out, stderr bytes.Buffer
	if code := run([]string{"--config", cfg, "--html-out", htmlPath, "--json-out", jsonPath}, &out, &stderr); code != 0 {
		t.Fatalf("code=%d err=%s", code, stderr.String())
	}
	if hits.Load() != 1 {
		t.Fatalf("endpoint contacted %d times; want one capture", hits.Load())
	}
	if !strings.HasPrefix(out.String(), "InfraDoctor | ") {
		t.Fatalf("text summary missing on stdout: %q", out.String())
	}
	var report struct {
		CapturedAt time.Time `json:"captured_at"`
		Checks     []struct{ Name string }
	}
	b, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &report); err != nil {
		t.Fatal(err)
	}
	page, err := os.ReadFile(htmlPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(page), "<!doctype html>") || !strings.Contains(string(page), report.CapturedAt.UTC().Format("02 Jan 2006 · 15:04 UTC")) {
		t.Fatal("HTML report does not match the JSON capture")
	}
}

func TestMultipleOutputArguments(t *testing.T) {
	dir := t.TempDir()
	same := filepath.Join(dir, "r.json")
	for _, args := range [][]string{
		{"--demo", "--json-out", same, "--out", same},
		{"--demo", "--html-out", same, "--json-out", filepath.Join(dir, ".", "r.json")},
		{"--check-config", "--html-out", same},
		{"--check-config", "--json-out", same},
	} {
		var out, stderr bytes.Buffer
		if code := run(args, &out, &stderr); code != 64 {
			t.Errorf("%v: code=%d", args, code)
		}
	}
	// If any output path exists, nothing is collected and no file is left behind.
	existing := filepath.Join(dir, "existing.json")
	if err := os.WriteFile(existing, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	htmlPath := filepath.Join(dir, "new.html")
	var out, stderr bytes.Buffer
	if code := run([]string{"--demo", "--html-out", htmlPath, "--json-out", existing}, &out, &stderr); code != 74 {
		t.Fatalf("code=%d", code)
	}
	if _, err := os.Stat(htmlPath); !os.IsNotExist(err) {
		t.Fatalf("claimed HTML output left behind: %v", err)
	}
	if b, _ := os.ReadFile(existing); string(b) != "keep" {
		t.Fatalf("existing output changed: %q", b)
	}
	// --out with --json-out writes both files and nothing to stdout.
	textPath, jsonPath := filepath.Join(dir, "r.txt"), filepath.Join(dir, "both.json")
	out.Reset()
	if code := run([]string{"--demo", "--out", textPath, "--json-out", jsonPath}, &out, &stderr); code != 0 || out.Len() != 0 {
		t.Fatalf("code=%d stdout=%q", code, out.String())
	}
	for _, p := range []string{textPath, jsonPath} {
		if info, err := os.Stat(p); err != nil || info.Size() == 0 {
			t.Fatalf("%s not written: %v", p, err)
		}
	}
}
