package doctor

import (
	"context"
	"errors"
	"io/fs"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// deniedFS refuses the listed paths as an unprivileged user would see them.
type deniedFS struct {
	fs.FS
	deny map[string]bool
}

func (d deniedFS) Open(name string) (fs.File, error) {
	if d.deny[name] {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrPermission}
	}
	return d.FS.Open(name)
}

func deny(e sysEnv, paths ...string) sysEnv {
	d := deniedFS{FS: e.fs, deny: map[string]bool{}}
	for _, p := range paths {
		d.deny[p] = true
	}
	e.fs = d
	return e
}

type autoCase struct {
	name   string
	env    sysEnv
	status Status
	value  string // checked when set
	detail string // substring, checked when set
}

func runAutoCases(t *testing.T, check func(sysEnv) Check, cases []autoCase) {
	t.Helper()
	for _, tc := range cases {
		r := check(tc.env)
		if r.Status != tc.status || (tc.value != "" && r.Value != tc.value) || !strings.Contains(r.Detail, tc.detail) {
			t.Errorf("%s: got %s %q %q", tc.name, r.Status, r.Value, r.Detail)
		}
		if r.Detail == "" || r.NextStep == "" {
			t.Errorf("%s: missing interpretation: %+v", tc.name, r)
		}
	}
}

func TestAutomaticChecksRequireLinux(t *testing.T) {
	c := DefaultConfig()
	e := fixtureEnv(map[string]string{"proc/meminfo": "SwapTotal: 0 kB\nSwapFree: 0 kB\n", "proc/mdstat": ""})
	e.goos = "windows"
	for _, r := range []Check{
		swap(e, c), oomKills(e), timeSync(e), rebootRequired(e), kernelTaint(e), fileHandles(e, c),
		conntrack(e, c), readOnlyMounts(e), softwareRAID(e), failedUnits(context.Background(), e),
		pressure(e, idCPUPressure), pressure(e, idMemoryPressure), pressure(e, idIOPressure),
		localFilesystems(context.Background(), e, c, nil),
	} {
		if r.Status != Unknown || !strings.Contains(r.Detail, "requires Linux") || r.Reason != reasonUnsupported {
			t.Errorf("%s on Windows: %+v", r.Name, r)
		}
	}
}

func TestSwap(t *testing.T) {
	c := DefaultConfig()
	mem := func(s string) sysEnv { return fixtureEnv(map[string]string{"proc/meminfo": s}) }
	runAutoCases(t, func(e sysEnv) Check { return swap(e, c) }, []autoCase{
		{"no swap", mem("MemTotal: 100 kB\nSwapTotal: 0 kB\nSwapFree: 0 kB\n"), Pass, "none", "No swap"},
		{"half used", mem("SwapTotal: 2097152 kB\nSwapFree: 1048576 kB\n"), Pass, "50.0%", "2.0 GiB"},
		{"nearly full", mem("SwapTotal: 1000 kB\nSwapFree: 50 kB\n"), Fail, "95.0%", ""},
		{"free exceeds total", mem("SwapTotal: 10 kB\nSwapFree: 20 kB\n"), Unknown, "", "invalid"},
		{"missing counter", mem("SwapTotal: 10 kB\n"), Unknown, "", "invalid"},
		{"duplicate counter", mem("SwapTotal: 10 kB\nSwapFree: 5 kB\nSwapFree: 5 kB\n"), Unknown, "", ""},
		{"unreadable", deny(mem("SwapTotal: 0 kB\nSwapFree: 0 kB\n"), "proc/meminfo"), Unknown, "", "Cannot read"},
	})
	if r := swap(mem("SwapTotal: 1000 kB\nSwapFree: 100 kB\n"), c); !strings.Contains(r.NextStep, "VmSwap") {
		t.Errorf("high swap next step: %q", r.NextStep)
	}
}

func TestOOMKills(t *testing.T) {
	vm := func(vmstat, uptime string) sysEnv {
		files := map[string]string{"proc/vmstat": vmstat}
		if uptime != "" {
			files["proc/uptime"] = uptime
		}
		return fixtureEnv(files)
	}
	runAutoCases(t, oomKills, []autoCase{
		{"none", vm("pgfault 12\noom_kill 0\n", "90.5 10.0"), Pass, "0", "since boot (up 1 minute)"},
		{"one", vm("oom_kill 1\n", "7200 1"), Warn, "1", "1 process killed by the kernel out-of-memory killer since boot (up 2 hours)"},
		{"several", vm("oom_kill 3\n", "273600 1"), Warn, "3", "3 processes"},
		{"no uptime", vm("oom_kill 2\n", ""), Warn, "2", "since boot."},
		{"old kernel", vm("pgfault 12\n", ""), Unknown, "", "4.13"},
		{"duplicate", vm("oom_kill 1\noom_kill 2\n", ""), Unknown, "", "Invalid"},
		{"malformed", vm("oom_kill x\n", ""), Unknown, "", "Invalid"},
		{"unreadable", deny(vm("oom_kill 0\n", ""), "proc/vmstat"), Unknown, "", "Cannot read"},
	})
}

func TestTimeSync(t *testing.T) {
	clock := func(s clockState, err error) sysEnv {
		e := fixtureEnv(nil)
		e.clock = func() (clockState, error) { return s, err }
		return e
	}
	runAutoCases(t, timeSync, []autoCase{
		{"synced", clock(clockState{synced: true, estErrorUS: 1500}, nil), Pass, "synchronized", "1.5 ms"},
		{"unsynced", clock(clockState{}, nil), Warn, "not synchronized", "Clock drift"},
		{"unavailable", clock(clockState{}, errors.New("EPERM")), Unknown, "", "Cannot query"},
	})
}

func TestKernelVersions(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{
		{"5.15.0-100-generic", "5.15.0-91-generic", 1},
		{"6.1.0", "6.1.0", 0},
		{"6.1", "6.1.0", -1},
		{"4.19.0-0100", "4.19.0-99", 1},
		{"5.14.0-427.13.1.el9_4.x86_64", "5.14.0-362.8.1.el9_3.x86_64", 1},
		{"6.10.0", "6.9.12", 1},
	} {
		if got := compareVersions(tc.a, tc.b); got != tc.want {
			t.Errorf("compareVersions(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
		if got := compareVersions(tc.b, tc.a); got != -tc.want {
			t.Errorf("compareVersions(%q, %q) = %d, want %d", tc.b, tc.a, got, -tc.want)
		}
	}
	for release, want := range map[string]string{
		"5.15.0-91-generic":     "generic",
		"6.1.0-18-cloud-amd64":  "cloud-amd64",
		"6.8.0-1015-aws":        "aws",
		"6.6.8-arch1-1":         "",
		"5.14.0-362.el9.x86_64": "",
		"6.1.0-rpi7-rpi-v8":     "rpi-v8",
	} {
		if got := kernelFlavor(release); got != want {
			t.Errorf("kernelFlavor(%q) = %q, want %q", release, got, want)
		}
	}
}

func TestRebootRequired(t *testing.T) {
	kernels := func(running string, installed ...string) map[string]string {
		files := map[string]string{"proc/sys/kernel/osrelease": running + "\n"}
		for _, k := range installed {
			files["lib/modules/"+k+"/modules.dep"] = ""
		}
		return files
	}
	with := func(files map[string]string, extra map[string]string) sysEnv {
		for k, v := range extra {
			files[k] = v
		}
		return fixtureEnv(files)
	}
	current := kernels("5.15.0-91-generic", "5.15.0-91-generic", "5.15.0-86-generic")
	runAutoCases(t, rebootRequired, []autoCase{
		{"current", fixtureEnv(current), Pass, "not required", "5.15.0-91-generic is the newest installed"},
		{"flag", with(kernels("5.15.0-91-generic", "5.15.0-91-generic"), map[string]string{"run/reboot-required": "*** System restart required ***\n", "run/reboot-required.pkgs": "libc6\nlinux-image-generic\n"}), Warn, "required", "2 updated package(s)"},
		{"flag without package list", with(kernels("5.15.0-91-generic"), map[string]string{"run/reboot-required": ""}), Warn, "required", "/run/reboot-required"},
		{"newer kernel", with(kernels("5.15.0-91-generic", "5.15.0-91-generic", "5.15.0-100-generic", "6.8.0-1-lowlatency"), map[string]string{"lib/modules/5.15.0-200-generic/vmlinuz": ""}), Warn, "required", "Kernel 5.15.0-100-generic is installed but 5.15.0-91-generic is running"},
		{"other flavor only", fixtureEnv(kernels("6.1.0-18-cloud-amd64", "6.1.0-18-cloud-amd64", "6.1.0-20-amd64")), Pass, "not required", ""},
		{"no modules directory", fixtureEnv(map[string]string{"proc/sys/kernel/osrelease": "6.1.0\n"}), Unknown, "", "/lib/modules"},
		{"no release", fixtureEnv(kernels("", "6.1.0")), Unknown, "", "running kernel"},
		{"flag unreadable", deny(fixtureEnv(current), "run/reboot-required"), Unknown, "", "reboot-required flag"},
	})
}

func TestKernelTaint(t *testing.T) {
	taint := func(v string) sysEnv { return fixtureEnv(map[string]string{"proc/sys/kernel/tainted": v}) }
	runAutoCases(t, kernelTaint, []autoCase{
		{"clean", taint("0\n"), Pass, "not tainted", ""},
		{"out-of-tree module", taint("4096\n"), Pass, "O", "Informational taint flags only: O (out-of-tree module loaded)"},
		{"warning and module", taint("4608\n"), Warn, "WO", "W (kernel issued a warning). Informational: O"},
		{"oops", taint("128\n"), Warn, "D", "kernel died recently"},
		{"machine check", taint("16"), Warn, "M", "hardware error"},
		{"unknown bit", taint("1099511627776"), Pass, "?", "bit 40"},
		{"malformed", taint("tainted"), Unknown, "", "Invalid"},
		{"unreadable", deny(taint("0"), "proc/sys/kernel/tainted"), Unknown, "", "Cannot read"},
	})
}

func TestFileHandles(t *testing.T) {
	c := DefaultConfig()
	nr := func(s string) sysEnv { return fixtureEnv(map[string]string{"proc/sys/fs/file-nr": s}) }
	runAutoCases(t, func(e sysEnv) Check { return fileHandles(e, c) }, []autoCase{
		{"low", nr("1024\t0\t102400\n"), Pass, "1.0%", "1024 file handles in use system-wide, of 102400."},
		{"high", nr("98000 0 100000\n"), Fail, "98.0%", ""},
		{"over the limit", nr("100500 0 100000\n"), Fail, "100.0%", "100500 file handles"},
		{"unlimited", nr("2048 0 9223372036854775807\n"), Pass, "0.0%", "effectively unlimited"},
		{"unused exceeds allocated", nr("1 2 3\n"), Unknown, "", "Invalid"},
		{"zero maximum", nr("1 0 0\n"), Unknown, "", "Invalid"},
		{"malformed", nr("1 0\n"), Unknown, "", "Invalid"},
		{"unreadable", deny(nr("1 0 2"), "proc/sys/fs/file-nr"), Unknown, "", "Cannot read"},
	})
	if r := fileHandles(nr("98000 0 100000"), c); !strings.Contains(r.NextStep, "/proc/<pid>/fd") {
		t.Errorf("high file handles next step: %q", r.NextStep)
	}
}

func TestConntrack(t *testing.T) {
	c := DefaultConfig()
	ct := func(count, max string) sysEnv {
		files := map[string]string{}
		if count != "" {
			files["proc/sys/net/netfilter/nf_conntrack_count"] = count
		}
		if max != "" {
			files["proc/sys/net/netfilter/nf_conntrack_max"] = max
		}
		return fixtureEnv(files)
	}
	runAutoCases(t, func(e sysEnv) Check { return conntrack(e, c) }, []autoCase{
		{"not loaded", ct("", ""), Pass, "not loaded", ""},
		{"low", ct("100\n", "1000\n"), Pass, "10.0%", "100 of 1000"},
		{"full", ct("990\n", "1000\n"), Fail, "99.0%", "drops new connections"},
		{"over a lowered limit", ct("1200", "1000"), Fail, "100.0%", ""},
		{"count only", ct("10", ""), Unknown, "", "Cannot read"},
		{"zero maximum", ct("0", "0"), Unknown, "", "Invalid"},
		{"unreadable", deny(ct("1", "10"), "proc/sys/net/netfilter/nf_conntrack_count"), Unknown, "", "Cannot read"},
	})
}

const fstabFixture = `# /etc/fstab: static file system information.
UUID=1111 /               ext4    errors=remount-ro 0 1
UUID=2222 /data           xfs     defaults,noatime  0 2
UUID=3333 /boot           ext4    ro                0 2
/dev/sr0  /media/cdrom    iso9660 user,noauto       0 0
UUID=4444 none            swap    sw                0 0
UUID=5555 /mnt/space\040dir ext4  defaults          0 2
UUID=6666 /backup         ext4    defaults,nofail   0 2
`

// mountinfoLine builds a /proc/self/mountinfo line.
func mountinfoLine(id int, mount, mountOpts, superOpts string) string {
	return strings.Join([]string{"2" + string(rune('0'+id)), "1", "8:1", "/", mount, mountOpts, "shared:1", "-", "ext4", "/dev/sda1", superOpts}, " ") + "\n"
}

func TestReadOnlyMounts(t *testing.T) {
	env := func(fstab, mountinfo string) sysEnv {
		files := map[string]string{"proc/self/mountinfo": mountinfo}
		if fstab != "" {
			files["etc/fstab"] = fstab
		}
		return fixtureEnv(files)
	}
	healthy := mountinfoLine(1, "/", "rw,relatime", "rw") + mountinfoLine(2, "/data", "rw,noatime", "rw") +
		mountinfoLine(3, "/boot", "ro,relatime", "ro") + mountinfoLine(4, `/mnt/space\040dir`, "rw", "rw")
	runAutoCases(t, readOnlyMounts, []autoCase{
		{"healthy", env(fstabFixture, healthy), Pass, "none", "The 3 filesystems configured read-write in /etc/fstab that are mounted are all read-write."},
		{"remounted after an error", env(fstabFixture, mountinfoLine(1, "/", "rw,relatime", "ro,errors=remount-ro")+mountinfoLine(2, "/data", "rw", "rw")), Fail, "1 read-only", "1 of 2 filesystems"},
		{"mounted read-only", env(fstabFixture, healthy+mountinfoLine(5, `/mnt/space\040dir`, "ro", "rw")), Fail, "1 read-only", ""},
		{"stacked mount, top is read-write", env(fstabFixture, mountinfoLine(1, "/data", "ro", "ro")+mountinfoLine(2, "/data", "rw", "rw")), Pass, "none", "The 1 filesystem configured read-write in /etc/fstab that is mounted is read-write."},
		{"nothing from fstab mounted", env(fstabFixture, mountinfoLine(1, "/srv", "ro", "ro")), Pass, "none", "currently mounted"},
		{"no fstab", env("", healthy), Unknown, "", "No /etc/fstab"},
		{"malformed fstab", env("UUID=1 /\n", healthy), Unknown, "", "Unexpected"},
		{"malformed mountinfo", env(fstabFixture, "25 1 8:1 / / rw\n"), Unknown, "", "Unexpected"},
		{"mount table unreadable", deny(env(fstabFixture, healthy), "proc/self/mountinfo"), Unknown, "", "current mount table"},
		{"fstab unreadable", deny(env(fstabFixture, healthy), "etc/fstab"), Unknown, "", "Cannot read /etc/fstab"},
	})
	r := readOnlyMounts(env(fstabFixture, mountinfoLine(1, "/", "rw", "ro")+mountinfoLine(2, "/data", "ro", "rw")+mountinfoLine(3, `/mnt/space\040dir`, "ro", "ro")))
	if want := []string{"/", "/data", "/mnt/space dir"}; !reflect.DeepEqual(r.Items, want) || !strings.Contains(r.NextStep, "journalctl -k") {
		t.Errorf("read-only items %q, next step %q", r.Items, r.NextStep)
	}
}

const mdHealthy = `Personalities : [raid1] [raid6] [raid5] [raid4] [raid0]
md0 : active raid1 sdb1[1] sda1[0]
      1046528 blocks super 1.2 [2/2] [UU]

md1 : active (auto-read-only) raid5 sdc[2] sdb[1] sda[0]
      2093056 blocks super 1.2 level 5, 512k chunk, algorithm 2 [3/3] [UUU]
      bitmap: 0/8 pages [0KB], 65536KB chunk

md2 : active raid0 sde[1] sdd[0]
      2093056 blocks super 1.2 512k chunks

unused devices: <none>
`

func TestSoftwareRAID(t *testing.T) {
	md := func(s string) sysEnv { return fixtureEnv(map[string]string{"proc/mdstat": s}) }
	runAutoCases(t, softwareRAID, []autoCase{
		{"healthy", md(mdHealthy), Pass, "3 healthy", "The 3 software RAID arrays are all active"},
		{"one healthy", md("md0 : active raid1 sdb1[1] sda1[0]\n      1046528 blocks super 1.2 [2/2] [UU]\n"), Pass, "1 healthy", "The software RAID array is active"},
		{"no arrays", md("Personalities : \nunused devices: <none>\n"), Pass, "no arrays", "No Linux software RAID arrays are configured"},
		{"driver not loaded", fixtureEnv(nil), Pass, "no arrays", "not loaded"},
		{"degraded", md("md0 : active raid1 sda1[0]\n      1046528 blocks super 1.2 [2/1] [U_]\n"), Fail, "1 degraded", "another disk failure"},
		{"recovering", md("md0 : active raid1 sdb1[2] sda1[0]\n      1046528 blocks super 1.2 [2/1] [U_]\n      [==>..................]  recovery = 12.6% (132096/1046528) finish=0.6min speed=22016K/sec\n"), Fail, "1 degraded", ""},
		{"resync", md("md0 : active raid1 sdb1[1] sda1[0]\n      1046528 blocks super 1.2 [2/2] [UU]\n      [=>...................]  resync =  5.0% (52352/1046528) finish=1.2min speed=13088K/sec\n"), Warn, "rebuilding", "redundancy is reduced"},
		{"resync pending", md("md0 : active raid1 sdb1[1] sda1[0]\n      1046528 blocks super 1.2 [2/2] [UU]\n        resync=PENDING\n"), Warn, "rebuilding", ""},
		{"scheduled check", md("md0 : active raid1 sdb1[1] sda1[0]\n      1046528 blocks super 1.2 [2/2] [UU]\n      [=====>...............]  check = 30.0% (314368/1046528) finish=0.5min speed=24182K/sec\n"), Pass, "1 healthy", ""},
		{"inactive", md("md127 : inactive sdb[1](S)\n      1046528 blocks super 1.2\n"), Fail, "1 degraded", "degraded or inactive"},
		{"malformed header", md("md0 : weird raid1\n"), Unknown, "", "Unexpected"},
		{"unreadable", deny(md(mdHealthy), "proc/mdstat"), Unknown, "", "Cannot read"},
	})
	if r := softwareRAID(md(mdHealthy)); !reflect.DeepEqual(r.Items, []string{"md0: healthy raid1 [2/2] [UU]", "md1: healthy raid5 [3/3] [UUU]", "md2: healthy raid0"}) {
		t.Errorf("healthy items: %q", r.Items)
	}
	r := softwareRAID(md("md0 : active raid1 sdb1[2] sda1[0]\n      1046528 blocks super 1.2 [2/1] [U_]\n      recovery = 12.6%\nmd127 : inactive sdb[1](S)\n"))
	if !reflect.DeepEqual(r.Items, []string{"md0: degraded, rebuilding raid1 [2/1] [U_]", "md127: inactive"}) || !strings.Contains(r.NextStep, "mdadm --detail") {
		t.Errorf("broken items %q, next step %q", r.Items, r.NextStep)
	}
}

func TestFailedUnits(t *testing.T) {
	var gotName string
	var gotArgs []string
	systemctl := func(out string, err error) sysEnv {
		e := fixtureEnv(nil)
		e.run = func(_ context.Context, name string, args ...string) ([]byte, error) {
			gotName, gotArgs = name, args
			return []byte(out), err
		}
		return e
	}
	check := func(e sysEnv) Check { return failedUnits(context.Background(), e) }
	runAutoCases(t, check, []autoCase{
		{"none", systemctl("", nil), Pass, "none", "no failed units"},
		{"two", systemctl("nginx.service loaded failed failed A high performance web server\n● backup-nightly.timer loaded failed failed Nightly backup\n", nil), Warn, "2 failed", "2 unit(s)"},
		{"unavailable", systemctl("", errors.New("exit status 1")), Unknown, "", "systemd may be unavailable"},
		{"unexpected output", systemctl("0 loaded units listed.\n", nil), Unknown, "", "Unexpected"},
	})
	if gotName != "systemctl" || !reflect.DeepEqual(gotArgs, []string{"list-units", "--state=failed", "--no-legend", "--no-pager", "--plain"}) {
		t.Errorf("ran %s %q", gotName, gotArgs)
	}
	r := check(systemctl("nginx.service loaded failed failed Web\n* getty@tty1.service loaded failed failed Getty\n", nil))
	if !reflect.DeepEqual(r.Items, []string{"nginx.service", "getty@tty1.service"}) || !strings.Contains(r.NextStep, "journalctl -u") {
		t.Errorf("failed unit items %q, next step %q", r.Items, r.NextStep)
	}
	var many strings.Builder
	for i := 0; i < maxItems+5; i++ {
		many.WriteString("unit" + strings.Repeat("x", i) + ".service loaded failed failed X\n")
	}
	if r := check(systemctl(many.String(), nil)); len(r.Items) != maxItems || r.Value != "25 failed" {
		t.Errorf("items not capped: %d items, value %q", len(r.Items), r.Value)
	}
	// A deadline while systemctl runs is UNKNOWN, never "no failed units".
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if r := failedUnits(ctx, systemctl("", nil)); r.Status != Unknown {
		t.Errorf("canceled listing: %+v", r)
	}
}

func FuzzAutomaticParsers(f *testing.F) {
	for _, seed := range []string{fstabFixture, mdHealthy, mountinfoLine(1, "/", "rw", "ro"), "SwapTotal: 10 kB\nSwapFree: 5 kB", "oom_kill 3", "1024 0 102400", `/mnt/a\040b`, "nginx.service loaded failed failed X", psiIdle, "/web|restarting|1|true|3|none|always\n/db|running|0|false|0|healthy|unless-stopped", "0123456789ab\nfedcba987654"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if total, free, err := swapUsage(s); err == nil && free > total {
			t.Fatalf("free swap exceeds total: %q", s)
		}
		if used, max, err := fileNr(s); err == nil && (max == 0 || cappedPercent(used, max) > 100) {
			t.Fatalf("invalid file handles %d/%d: %q", used, max, s)
		}
		_, _, _ = counterValue(s, "oom_kill")
		_ = unescapeMount(s)
		if m, err := mountStates(s); err == nil && len(m) == 0 {
			t.Fatalf("empty mount table accepted: %q", s)
		}
		if entries, err := parseMountInfo(s); err == nil {
			points, more := discoverLocalFS(entries, []string{"/"})
			if len(points) > maxLocalFS || more < 0 || !sort.StringsAreSorted(points) {
				t.Fatalf("discovery unbounded or unsorted: %q", s)
			}
			for _, p := range points {
				if !strings.HasPrefix(p, "/") || skippedPoint(p) {
					t.Fatalf("discovered %q: %q", p, s)
				}
			}
		}
		if mounts, err := fstabReadWrite(s); err == nil {
			for _, mp := range mounts {
				if !strings.HasPrefix(mp, "/") {
					t.Fatalf("relative fstab mount %q: %q", mp, s)
				}
			}
		}
		if arrays, err := parseMDStat(s); err == nil {
			for _, a := range arrays {
				if a.name == "" {
					t.Fatalf("unnamed array: %q", s)
				}
			}
		}
		if units, ok := parseFailedUnits(s); ok {
			for _, u := range units {
				if !validUnitName(u) {
					t.Fatalf("invalid unit %q accepted: %q", u, s)
				}
			}
		}
		if some, full, _, err := parsePSI(s); err == nil {
			for _, v := range []float64{some.avg10, some.avg60, some.avg300, full.avg10, full.avg60, full.avg300} {
				if v < 0 || v > 100 || v != v {
					t.Fatalf("pressure average %v out of range: %q", v, s)
				}
			}
		}
		if cs, ok := parseInventory(s); ok {
			for _, c := range cs {
				if !validContainerName(c.name) || c.restarts < 0 || strings.ContainsAny(c.finding(), "|\n") {
					t.Fatalf("invalid container accepted: %q", s)
				}
			}
		}
		if ids, ok := parseContainerIDs(s); ok {
			for _, id := range ids {
				if !validContainerID(id) {
					t.Fatalf("invalid container ID %q: %q", id, s)
				}
			}
		}
		_ = compareVersions(s, "5.15.0-91-generic")
		_ = kernelFlavor(s)
		letters, problems, info := decodeTaint(uint64(len(s)) * 2654435761)
		if len(problems)+len(info) != len([]rune(letters)) {
			t.Fatalf("taint flags and letters disagree for %q", s)
		}
	})
}
