package doctor

import (
	"io/fs"
	"strings"
	"syscall"
	"testing"
)

const psiIdle = "some avg10=0.00 avg60=0.00 avg300=0.00 total=0\nfull avg10=0.00 avg60=0.00 avg300=0.00 total=0\n"

// errFS fails the listed paths with the given errors.
type errFS struct {
	fs.FS
	errs map[string]error
}

func (e errFS) Open(name string) (fs.File, error) {
	if err, ok := e.errs[name]; ok {
		return nil, &fs.PathError{Op: "open", Path: name, Err: err}
	}
	return e.FS.Open(name)
}

func psi(some, full string) string {
	out := "some " + some + " total=123456\n"
	if full != "" {
		out += "full " + full + " total=789\n"
	}
	return out
}

func TestPressure(t *testing.T) {
	env := func(file, body string) sysEnv { return fixtureEnv(map[string]string{file: body}) }
	failing := func(file string, err error) sysEnv {
		e := fixtureEnv(nil)
		e.fs = errFS{FS: e.fs, errs: map[string]error{file: err}}
		return e
	}
	mem, io, cpu := "proc/pressure/memory", "proc/pressure/io", "proc/pressure/cpu"
	for _, tc := range []struct {
		name, id string
		env      sysEnv
		status   Status
		value    string
		reason   string
	}{
		{"idle memory", idMemoryPressure, env(mem, psiIdle), Pass, "some 0.0% · full 0.0%", ""},
		{"memory stalls", idMemoryPressure, env(mem, psi("avg10=31.20 avg60=24.60 avg300=18.40", "avg10=10.50 avg60=7.90 avg300=5.60")), Warn, "some 24.6% · full 7.9%", ""},
		{"memory full shown at limit", idMemoryPressure, env(mem, psi("avg10=1 avg60=10.00 avg300=1", "avg10=1 avg60=4.96 avg300=1")), Warn, "some 10.0% · full 5.0%", ""},
		{"io full just below", idIOPressure, env(io, psi("avg10=1 avg60=10.00 avg300=1", "avg10=1 avg60=4.94 avg300=1")), Pass, "some 10.0% · full 4.9%", ""},
		{"io without full line", idIOPressure, env(io, psi("avg10=1 avg60=2.00 avg300=1", "")), Pass, "some 2.0%", ""},
		{"cpu shown at limit", idCPUPressure, env(cpu, psi("avg10=1 avg60=19.96 avg300=1", "")), Warn, "some 20.0%", ""},
		// System-wide CPU "full" is not meaningful, so it is never judged.
		{"cpu full ignored", idCPUPressure, env(cpu, psi("avg10=1 avg60=1.00 avg300=1", "avg10=1 avg60=50.00 avg300=1")), Pass, "some 1.0%", ""},
		{"no psi", idCPUPressure, fixtureEnv(nil), Unknown, "", reasonUnsupported},
		{"psi disabled at boot", idMemoryPressure, failing(mem, syscall.EOPNOTSUPP), Unknown, "", reasonUnsupported},
		{"permission denied", idIOPressure, failing(io, fs.ErrPermission), Unknown, "", reasonAccess},
		{"malformed average", idMemoryPressure, env(mem, psi("avg10=x avg60=1 avg300=1", "")), Unknown, "", ""},
		{"out of range", idMemoryPressure, env(mem, psi("avg10=1 avg60=101 avg300=1", "")), Unknown, "", ""},
		{"missing some line", idMemoryPressure, env(mem, "full avg10=0.00 avg60=0.00 avg300=0.00 total=0\n"), Unknown, "", ""},
		{"duplicate line", idMemoryPressure, env(mem, psi("avg10=1 avg60=1 avg300=1", "")+psi("avg10=1 avg60=1 avg300=1", "")), Unknown, "", ""},
		{"extra field", idMemoryPressure, env(mem, "some avg10=0 avg60=0 avg300=0 total=0 x=1\n"), Unknown, "", ""},
		{"empty", idMemoryPressure, env(mem, ""), Unknown, "", ""},
	} {
		r := pressure(tc.env, tc.id)
		if r.Status != tc.status || (tc.value != "" && r.Value != tc.value) || r.Reason != tc.reason {
			t.Errorf("%s: got %s %q reason %q: %s", tc.name, r.Status, r.Value, r.Reason, r.Detail)
		}
		if r.Detail == "" || r.NextStep == "" {
			t.Errorf("%s: missing interpretation: %+v", tc.name, r)
		}
		if r.Name != pressureKinds[tc.id].label {
			t.Errorf("%s: label %q", tc.name, r.Name)
		}
	}
	r := pressure(fixtureEnv(nil), idMemoryPressure)
	if !strings.Contains(r.NextStep, "psi=1") {
		t.Errorf("unsupported next step should explain how to enable PSI: %q", r.NextStep)
	}
	r = pressure(failing(io, fs.ErrPermission), idIOPressure)
	if !strings.Contains(r.Detail, "Permission was denied") {
		t.Errorf("permission detail: %q", r.Detail)
	}
	r = pressure(env(io, psi("avg10=40 avg60=30.00 avg300=20", "avg10=9 avg60=8 avg300=7")), idIOPressure)
	if !strings.Contains(r.NextStep, "iostat") || !strings.Contains(r.Threshold, "full >= 5%") || !strings.Contains(r.Detail, "full 9.0% / 7.0%") {
		t.Errorf("io warning: %+v", r)
	}
}
