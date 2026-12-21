package doctor

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"io"
	"log"
	"math"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRunnerKeepsCompletedResultsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	jobs := []job{{name: "disk", category: "Storage", run: func(context.Context) Check {
		// A check that ignores its context (like a blocking statfs) completes
		// after the run is canceled; its genuine observation must survive.
		cancel()
		return result("disk", "Storage", Fail, "97.0%", "completed observation")
	}}}
	got := runJobs(ctx, 1, time.Second, jobs)[0]
	if got.Status != Fail || got.Value != "97.0%" {
		t.Fatalf("completed result discarded: %+v", got)
	}
}

func TestRunnerIsolatesPanics(t *testing.T) {
	jobs := []job{
		{name: "broken", category: "Test", run: func(context.Context) Check { panic("private runtime detail") }},
		{name: "fine", category: "Test", run: func(context.Context) Check { return result("fine", "Test", Pass, "ok", "fixture") }},
	}
	checks := runJobs(context.Background(), 2, time.Second, jobs)
	if checks[0].Status != Unknown || checks[0].Name != "broken" || strings.Contains(checks[0].Detail+checks[0].Value, "private") {
		t.Fatalf("panic not isolated: %+v", checks[0])
	}
	if checks[1].Status != Pass {
		t.Fatalf("other check affected: %+v", checks[1])
	}
}

func TestInodeUsage(t *testing.T) {
	c := DefaultConfig()
	if p, err := inodePercent(1000, 100); err != nil || p != 90 {
		t.Fatalf("inode percent: %v %v", p, err)
	}
	if _, err := inodePercent(10, 11); err == nil {
		t.Fatal("accepted free > total")
	}
	for _, v := range []struct {
		files, free uint64
		want        Status
		value       string
	}{{1000, 990, Pass, "1.0%"}, {1000, 150, Warn, "85.0%"}, {1000, 10, Fail, "99.0%"}, {0, 0, Pass, "n/a"}, {10, 20, Unknown, "—"}} {
		got := inodeCheck("/var", v.files, v.free, c)
		if got.Name != "Inodes /var" || got.Category != "Storage" || got.Status != v.want || got.Value != v.value {
			t.Errorf("%+v: %+v", v, got)
		}
		if v.want == Warn && !strings.Contains(got.NextStep, "df -i") {
			t.Errorf("inode next step: %+v", got)
		}
		if (got.Measure != nil) != (v.value != "n/a" && v.want != Unknown) {
			t.Errorf("measure presence: %+v", got)
		}
	}
}

func TestUtilizationMeasure(t *testing.T) {
	got := utilization("x", "Host", 83.24, DefaultConfig(), "d")
	if got.Measure == nil || got.Measure.Value != 83.2 || got.Measure.WarnAt != 80 || got.Measure.FailAt != 95 || got.Measure.Unit != "%" {
		t.Fatalf("measure: %+v", got.Measure)
	}
	if bad := utilization("x", "Host", math.NaN(), DefaultConfig(), "d"); bad.Measure != nil || bad.Status != Unknown {
		t.Fatalf("invalid value produced a measure: %+v", bad)
	}
}

func tlsServer(t *testing.T, validFor time.Duration) (*httptest.Server, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "infradoctor-test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(validFor),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	s.StartTLS()
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return s, pool
}

func TestCertificateExpiry(t *testing.T) {
	defer func() { tlsRoots = nil }()
	for _, v := range []struct {
		validFor time.Duration
		warnDays int
		want     Status
		expiry   bool
	}{{5 * 24 * time.Hour, 14, Warn, true}, {60 * 24 * time.Hour, 14, Pass, true}, {5 * 24 * time.Hour, 0, Pass, false}} {
		s, pool := tlsServer(t, v.validFor)
		tlsRoots = pool
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		got := httpCheck(ctx, Endpoint{Name: "site", Target: s.URL}, v.warnDays)
		cancel()
		s.Close()
		if got.Status != v.want || strings.Contains(got.Detail, "expires in") != v.expiry {
			t.Errorf("%+v: %+v", v, got)
		}
		if v.want == Warn && !strings.Contains(got.NextStep, "Renew") {
			t.Errorf("expiring certificate next step: %+v", got)
		}
	}
	if d := daysUntil(time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC), time.Date(2027, 1, 1, 13, 0, 0, 0, time.UTC)); d != 8 {
		t.Fatalf("days until: %d", d)
	}
}

func TestFindingsOrder(t *testing.T) {
	r := Report{Checks: []Check{{Name: "a", Status: Pass}, {Name: "b", Status: Unknown}, {Name: "c", Status: Warn}, {Name: "d", Status: Fail}, {Name: "e", Status: Warn}}}
	var names []string
	for _, c := range r.Findings() {
		names = append(names, c.Name)
	}
	if strings.Join(names, ",") != "d,c,e,b" {
		t.Fatalf("findings order: %v", names)
	}
}

func TestHTMLReportStructure(t *testing.T) {
	r, err := DemoReport()
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := WriteReport(&b, r, "html"); err != nil {
		t.Fatal(err)
	}
	html := b.String()
	for _, want := range []string{"<!doctype html>", "Action required", "Priority findings", `class="meter"`, `style="width:97.1%"`, `style="left:80.0%"`, `aria-valuenow="97.1"`, `id="show-FAIL"`, "Synthetic demo"} {
		if !strings.Contains(html, want) {
			t.Errorf("HTML missing %q", want)
		}
	}
	icon, err := os.ReadFile(filepath.Join("..", "..", "assets", "logo-icon.svg"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(html, `<link rel="icon" type="image/svg+xml" href="data:image/svg+xml;base64,`+base64.StdEncoding.EncodeToString(icon)+`">`) || !strings.Contains(html, `<use href="#logo"/>`) {
		t.Error("report logo or favicon is missing or differs from assets/logo-icon.svg")
	}
	if !strings.HasPrefix(html, "<!doctype html>") {
		t.Error("HTML has leading content before doctype")
	}
	if strings.Contains(html, "ZgotmplZ") || strings.Contains(html, "http://") || strings.Contains(html, "https://") {
		t.Error("HTML has a rejected template value or an external reference")
	}
	healthy := Report{Checks: []Check{{Name: "ok", Category: "Host", Status: Pass}}}
	b.Reset()
	if err := WriteReport(&b, healthy, "html"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "No issues found") || !strings.Contains(b.String(), "No check needs attention") || !strings.Contains(b.String(), `id="show-FAIL" disabled`) {
		t.Error("healthy report rendering")
	}
}

func TestCertDaysAndInodeLabels(t *testing.T) {
	for _, days := range []int{-1, 366} {
		c := DefaultConfig()
		c.CertWarnDays = days
		if c.Validate() == nil {
			t.Errorf("accepted cert_warn_days %d", days)
		}
	}
	c := DefaultConfig()
	c.CertWarnDays = 0
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	c.TCP = []Endpoint{{Name: "Inodes /", Target: "127.0.0.1:80"}}
	if c.Validate() == nil {
		t.Fatal("label colliding with an inode check accepted")
	}
}

func TestShippedConfigsAreValid(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "examples", "config.*.json"))
	if err != nil || len(paths) < 4 {
		t.Fatalf("example configs: %v %v", paths, err)
	}
	for _, p := range append(paths, filepath.Join("..", "..", "config.example.json")) {
		if _, err := LoadConfig(p); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
}

func FuzzParseConfig(f *testing.F) {
	for _, seed := range []string{`{}`, `{"workers":2}`, `{"mounts":["/","/var"],"cert_warn_days":0}`, `{"http":[{"name":"a","target":"https://example.com/h"}]}`, `{"tcp":[{"name":"a","target":"[::1]:80"}]}`, `{"a":{"b":[1,2,{"c":null}]}}`, `[]`, `{"Workers":1}`} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		c, err := parseConfig(b)
		if err == nil && c.Validate() != nil {
			t.Fatalf("accepted config fails validation: %q", b)
		}
	})
}

func FuzzHostParsers(f *testing.F) {
	for _, seed := range []string{"cpu 1 2 3 4 5 6 7 8 9 10", "MemTotal: 100 kB\nMemAvailable: 20 kB", "0.1 0.2 0.3 1/2 3", "LoadState=loaded\nActiveState=active"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if total, idle, err := cpuCounters(s); err == nil && idle > total {
			t.Fatalf("idle exceeds total: %q", s)
		}
		if p, err := memoryPercent(s); err == nil && !(p >= 0 && p <= 100) {
			t.Fatalf("memory percent %v: %q", p, s)
		}
		if v, err := loadValues(s); err == nil && v == "" {
			t.Fatalf("empty load value: %q", s)
		}
		if load, active, ok := unitProperties(s); ok && (load == "" || active == "") {
			t.Fatalf("empty unit property: %q", s)
		}
	})
}

func FuzzStorageArithmetic(f *testing.F) {
	f.Add(uint64(100), uint64(20), uint64(10), uint64(1000), uint64(100))
	f.Fuzz(func(t *testing.T, blocks, free, available, files, ffree uint64) {
		if p, err := filesystemPercent(blocks, free, available); err == nil && !(p >= 0 && p <= 100) {
			t.Fatalf("capacity percent %v", p)
		}
		if p, err := inodePercent(files, ffree); err == nil && !(p >= 0 && p <= 100) {
			t.Fatalf("inode percent %v", p)
		}
	})
}
