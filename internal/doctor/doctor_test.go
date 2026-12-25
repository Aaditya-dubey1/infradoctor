package doctor

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMemoryPercent(t *testing.T) {
	p, e := memoryPercent("MemTotal: 1000 kB\nMemAvailable: 200 kB\n")
	if e != nil || p != 80 {
		t.Fatalf("got %v %v", p, e)
	}
	for _, s := range []string{"", "MemTotal: 0 kB\nMemAvailable: 0 kB", "MemTotal: 100 kB\nMemAvailable: 101 kB", "MemTotal: 100 kB"} {
		if _, e := memoryPercent(s); e == nil {
			t.Errorf("accepted invalid memory: %q", s)
		}
	}
}
func TestCPUCounters(t *testing.T) {
	total, idle, e := cpuCounters("cpu 100 2 10 800 3 4 5 6 90 80\ncpu0 1 2")
	if e != nil || total != 930 || idle != 803 {
		t.Fatalf("%d %d %v", total, idle, e)
	}
}
func TestThresholds(t *testing.T) {
	c := DefaultConfig()
	for _, v := range []struct {
		n float64
		s Status
	}{{0, Pass}, {79.9, Pass}, {80, Warn}, {94.9, Warn}, {95, Fail}, {100, Fail}} {
		if got := percentStatus(v.n, c); got != v.s {
			t.Errorf("%f: got %s, want %s", v.n, got, v.s)
		}
	}
}
func TestConfigValidation(t *testing.T) {
	c := DefaultConfig()
	if e := c.Validate(); e != nil {
		t.Fatal(e)
	}
	c.Workers = 0
	if e := c.Validate(); e == nil {
		t.Fatal("zero workers allowed")
	}
	c = DefaultConfig()
	c.HTTP = []Endpoint{{"x", "file:///etc/passwd"}}
	if e := c.Validate(); e == nil {
		t.Fatal("file URL allowed")
	}
	c = DefaultConfig()
	c.Services = []string{"--help"}
	if e := c.Validate(); e == nil {
		t.Fatal("option-like unit name allowed")
	}
	c = DefaultConfig()
	c.HTTP = []Endpoint{{"x", "https://user:secret@example.com"}}
	if e := c.Validate(); e == nil {
		t.Fatal("URL credentials allowed")
	}
}
func TestLoadConfig(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	for _, s := range []string{`{"workers":0}`, `{"nonsense":4}`, `{} {}`} {
		if err := os.WriteFile(p, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadConfig(p); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
	if err := os.WriteFile(p, []byte(`{"workers":2}`), 0600); err != nil {
		t.Fatal(err)
	}
	c, e := LoadConfig(p)
	if e != nil || c.Workers != 2 || c.TimeoutSeconds != 5 {
		t.Fatalf("%+v %v", c, e)
	}
}
func TestHTTPCheck(t *testing.T) {
	for _, v := range []struct {
		code int
		want Status
	}{{200, Pass}, {302, Warn}, {503, Fail}} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if v.code == 302 {
				w.Header().Set("Location", "http://invalid.example")
			}
			w.WriteHeader(v.code)
		}))
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		got := httpCheck(ctx, Endpoint{"test", s.URL}, 14)
		cancel()
		s.Close()
		if got.Status != v.want {
			t.Errorf("%d: %+v", v.code, got)
		}
	}
}
func TestTCPCheck(t *testing.T) {
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if got := tcp(ctx, Endpoint{"test", l.Addr().String()}); got.Status != Pass {
		t.Fatalf("%+v", got)
	}
}
func TestDemoReportAndEscaping(t *testing.T) {
	r, e := DemoReport()
	if e != nil || !r.Demo || len(r.Checks) != 29 {
		t.Fatalf("%+v %v", r, e)
	}
	if r.Counts()[Fail] != 1 || r.Counts()[Warn] != 5 || r.ExitCode("fail") != 2 || r.ExitCode("none") != 0 {
		t.Fatal("unexpected status counts")
	}
	r.Host = "<script>alert(1)</script>"
	for _, format := range []string{"text", "json", "html"} {
		var b bytes.Buffer
		if e := WriteReport(&b, r, format); e != nil {
			t.Fatal(e)
		}
		if b.Len() == 0 {
			t.Fatal("empty output")
		}
		if format == "html" && strings.Contains(b.String(), "<script>alert(1)</script>") {
			t.Fatal("unescaped HTML")
		}
	}
}
func TestCanceledCollection(t *testing.T) {
	c := DefaultConfig()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r, e := Collect(ctx, c)
	if e != nil {
		t.Fatal(e)
	}
	for _, v := range r.Checks {
		if v.Status != Unknown {
			t.Errorf("canceled check: %+v", v)
		}
	}
}
