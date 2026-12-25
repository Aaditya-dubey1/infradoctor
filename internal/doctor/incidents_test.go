package doctor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
)

// An incident is a system state replayed end to end: files below the root,
// statfs answers, command output and the kernel clock, with the conclusions a
// report must reach. Each one starts from testdata/incidents/_base and
// overrides only what the incident changed. See testdata/incidents/README.md.
type incident struct {
	Description string                      `json:"description"`
	Hostname    string                      `json:"hostname"`
	Config      json.RawMessage             `json:"config"`
	Clock       *incidentClock              `json:"clock"`
	Files       map[string]*string          `json:"files"`    // null removes a base file
	Append      map[string]string           `json:"append"`   // lines added to a base file
	Statfs      map[string]*incidentStatfs  `json:"statfs"`   // null removes a base answer
	Commands    map[string]*incidentCommand `json:"commands"` // null removes a base command
	Expect      *incidentExpect             `json:"expect"`
}

type incidentClock struct {
	Synced     bool  `json:"synced"`
	EstErrorUS int64 `json:"est_error_us"`
}

type incidentStatfs struct {
	Blocks uint64 `json:"blocks"`
	Bfree  uint64 `json:"bfree"`
	Bavail uint64 `json:"bavail"`
	Files  uint64 `json:"files"`
	Ffree  uint64 `json:"ffree"`
	Stall  bool   `json:"stall"` // the call never returns, as on a dead NFS server
}

type incidentCommand struct {
	Stdout string `json:"stdout"`
	Fail   bool   `json:"fail"`
}

type incidentExpect struct {
	// Statuses maps a check ID, or an ID and result name separated by a
	// space, to its status. Every other result must be PASS.
	Statuses map[string]Status `json:"statuses"`
	Reasons  map[string]string `json:"reasons"`
	Focus    *Focus            `json:"focus"` // area, status and headline; nil when all pass
	Exit     map[string]int    `json:"exit"`  // --fail-on policy -> exit code
	// Private strings must reach the report and must not survive redaction.
	Private []string `json:"private"`
}

func readIncident(t *testing.T, file string) incident {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var in incident
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&in); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	return in
}

// sampledFS returns the second CPU sample (proc/stat.2) on the second read of
// proc/stat, as the CPU check reads it twice 250 ms apart.
type sampledFS struct {
	fstest.MapFS
	statReads atomic.Int32
}

func (s *sampledFS) sample(name string) string {
	if name == "proc/stat" && s.statReads.Add(1) > 1 {
		return "proc/stat.2"
	}
	return name
}

func (s *sampledFS) Open(name string) (fs.File, error) { return s.MapFS.Open(s.sample(name)) }

// ReadFile shadows MapFS.ReadFile, which fs.ReadFile prefers over Open.
func (s *sampledFS) ReadFile(name string) ([]byte, error) { return s.MapFS.ReadFile(s.sample(name)) }

// incidentEnv builds the system an incident describes on top of the base.
func incidentEnv(t *testing.T, base, in incident, baseRoot string) (sysEnv, Config) {
	t.Helper()
	files := fstest.MapFS{}
	err := fs.WalkDir(os.DirFS(baseRoot), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(os.DirFS(baseRoot), p)
		files[p] = &fstest.MapFile{Data: b}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for p, body := range in.Files {
		if !fs.ValidPath(p) {
			t.Fatalf("invalid fixture path %q", p)
		}
		if body == nil {
			delete(files, p)
			continue
		}
		files[p] = &fstest.MapFile{Data: []byte(*body)}
	}
	for p, lines := range in.Append {
		f := files[p]
		if f == nil {
			t.Fatalf("append to missing base file %q", p)
		}
		files[p] = &fstest.MapFile{Data: append(append([]byte(nil), f.Data...), lines...)}
	}
	stats := map[string]*incidentStatfs{}
	commands := map[string]*incidentCommand{}
	for _, layer := range []incident{base, in} {
		for k, v := range layer.Statfs {
			stats[k] = v
		}
		for k, v := range layer.Commands {
			commands[k] = v
		}
	}
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	host := base.Hostname
	if in.Hostname != "" {
		host = in.Hostname
	}
	clock := base.Clock
	if in.Clock != nil {
		clock = in.Clock
	}
	e := sysEnv{
		fs:   &sampledFS{MapFS: files},
		goos: "linux",
		run: func(_ context.Context, name string, args ...string) ([]byte, error) {
			c := commands[strings.Join(append([]string{name}, args...), " ")]
			if c == nil {
				return nil, &exec.Error{Name: name, Err: exec.ErrNotFound}
			}
			if c.Fail {
				return []byte(c.Stdout), errors.New("exit status 1")
			}
			return []byte(c.Stdout), nil
		},
		clock: func() (clockState, error) { return clockState{synced: clock.Synced, estErrorUS: clock.EstErrorUS}, nil },
		statfs: func(mount string) (fsStats, error) {
			s := stats[mount]
			if s == nil {
				return fsStats{}, &fs.PathError{Op: "statfs", Path: mount, Err: fs.ErrNotExist}
			}
			if s.Stall {
				<-release
			}
			return fsStats{Blocks: s.Blocks, Bfree: s.Bfree, Bavail: s.Bavail, Files: s.Files, Ffree: s.Ffree}, nil
		},
		hostname: func() (string, error) { return host, nil },
		docker:   dockerEnv{localHost: host},
	}
	c := DefaultConfig()
	if len(in.Config) > 0 {
		if c, err = parseConfig(in.Config); err != nil {
			t.Fatalf("config: %v", err)
		}
	}
	return e, c
}

func render(t *testing.T, r Report, format string) string {
	t.Helper()
	var b bytes.Buffer
	if err := WriteReport(&b, r, format); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// TestIncidents replays each recorded incident and checks the conclusions:
// every status, where Start here points, the exit codes, and that no private
// name survives redaction. A healthy base must produce no finding at all.
func TestIncidents(t *testing.T) {
	dir := filepath.Join("testdata", "incidents")
	base := readIncident(t, filepath.Join(dir, "_base", "incident.json"))
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, d := range entries {
		if d.IsDir() && !strings.HasPrefix(d.Name(), "_") {
			names = append(names, d.Name())
		}
	}
	sort.Strings(names)
	if len(names) < 10 {
		t.Fatalf("only %d incidents", len(names))
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			in := readIncident(t, filepath.Join(dir, name, "incident.json"))
			if in.Description == "" || in.Expect == nil {
				t.Fatal("incident needs a description and expectations")
			}
			e, c := incidentEnv(t, base, in, filepath.Join(dir, "_base", "root"))
			r, err := collect(context.Background(), c, e)
			if err != nil {
				t.Fatal(err)
			}
			text := render(t, r, "text")
			t.Logf("report:\n%s", text)
			want := in.Expect
			used := map[string]bool{}
			for _, ch := range r.Checks {
				key := ch.ID + " " + ch.Name
				status, ok := want.Statuses[key]
				if ok {
					used[key] = true
				} else if status, ok = want.Statuses[ch.ID]; ok {
					used[ch.ID] = true
				} else {
					status = Pass
				}
				if ch.Status != status {
					t.Errorf("%s %q: %s %q, want %s", ch.ID, ch.Name, ch.Status, ch.Value, status)
				}
				if reason, ok := want.Reasons[key]; ok && ch.Reason != reason {
					t.Errorf("%s %q: reason %q, want %q", ch.ID, ch.Name, ch.Reason, reason)
				}
			}
			for key := range want.Statuses {
				if !used[key] {
					t.Errorf("expected status for %q matches no result", key)
				}
			}
			switch {
			case want.Focus == nil && r.Focus != nil:
				t.Errorf("unexpected focus: %+v", r.Focus)
			case want.Focus != nil && r.Focus == nil:
				t.Errorf("no focus, want %+v", want.Focus)
			case want.Focus != nil:
				if r.Focus.Area != want.Focus.Area || r.Focus.Status != want.Focus.Status || r.Focus.Headline != want.Focus.Headline {
					t.Errorf("focus %s %s %q, want %s %s %q", r.Focus.Area, r.Focus.Status, r.Focus.Headline, want.Focus.Area, want.Focus.Status, want.Focus.Headline)
				}
			}
			for policy, code := range want.Exit {
				if got := r.ExitCode(policy); got != code {
					t.Errorf("--fail-on %s: exit %d, want %d", policy, got, code)
				}
			}
			safe := RedactLabels(r)
			for _, p := range want.Private {
				if !strings.Contains(text, p) {
					t.Errorf("private %q never reached the report; the redaction check would prove nothing", p)
				}
				for _, format := range []string{"text", "json", "html"} {
					if strings.Contains(render(t, safe, format), p) {
						t.Errorf("redacted %s report leaks %q", format, p)
					}
				}
			}
		})
	}
}

// The fixture tree must only use paths the checks could read on a real system.
func TestIncidentFixturePaths(t *testing.T) {
	err := filepath.WalkDir(filepath.Join("testdata", "incidents", "_base", "root"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel := filepath.ToSlash(p)
		rel = rel[strings.Index(rel, "/root/")+len("/root/"):]
		switch top, _, _ := strings.Cut(rel, "/"); top {
		case "proc", "etc", "lib", "run", "sys":
		default:
			t.Errorf("unexpected fixture path %s", path.Clean(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
