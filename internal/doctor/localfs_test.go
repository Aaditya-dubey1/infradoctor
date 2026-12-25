package doctor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// hostMounts is an Ubuntu 22.04 server's mount table with a data volume, an
// EFI partition, an NFS share, an automount point, a snap, a Docker overlay,
// a FUSE mount and a kubelet bind mount of the root filesystem.
const hostMounts = `22 27 0:20 / /sys rw,nosuid,nodev,noexec,relatime shared:7 - sysfs sysfs rw
23 27 0:21 / /proc rw,nosuid,nodev,noexec,relatime shared:12 - proc proc rw
24 27 0:5 / /dev rw,nosuid,relatime shared:2 - devtmpfs udev rw,size=4000000k,nr_inodes=1000000,mode=755
26 24 0:23 / /dev/shm rw,nosuid,nodev shared:4 - tmpfs tmpfs rw,inode64
25 27 0:22 / /run rw,nosuid,nodev,noexec,relatime shared:5 - tmpfs tmpfs rw,size=800000k,mode=755,inode64
27 1 253:0 / / rw,relatime shared:1 - ext4 /dev/mapper/ubuntu--vg-ubuntu--lv rw
30 27 7:0 / /snap/core20/1974 ro,nodev,relatime shared:20 - squashfs /dev/loop0 ro,errors=continue
40 27 8:2 / /boot rw,relatime shared:30 - ext4 /dev/sda2 rw
41 40 8:1 / /boot/efi rw,relatime shared:31 - vfat /dev/sda1 rw,fmask=0077
42 27 253:1 / /data rw,noatime shared:32 - xfs /dev/mapper/data rw,attr2,inode64
50 25 0:40 / /run/user/1000 rw,nosuid,nodev,relatime shared:40 - tmpfs tmpfs rw,size=400000k,mode=700,uid=1000,gid=1000,inode64
60 27 0:50 / /mnt/backup rw,relatime shared:50 - nfs4 10.0.0.5:/backup rw,vers=4.2
61 27 0:51 / /mnt/auto rw,relatime shared:51 - autofs systemd-1 rw,fd=50
70 27 0:60 / /var/lib/docker/overlay2/abc/merged rw,relatime - overlay overlay rw,lowerdir=/x
71 27 253:0 /var/lib/kubelet/pods/p1/volumes/v1 /var/lib/kubelet/pods/p1/volumes/kubernetes.io~empty-dir/cache rw,relatime shared:1 - ext4 /dev/mapper/ubuntu--vg-ubuntu--lv rw
72 27 0:61 / /mnt/fuse rw,nosuid,nodev,relatime - fuse.sshfs host:/ rw
`

// containerMounts is the mount table inside a Docker container with one volume.
const containerMounts = `500 400 0:70 / / rw,relatime - overlay overlay rw,lowerdir=/x
501 500 0:71 / /proc rw,nosuid,nodev,noexec,relatime - proc proc rw
502 500 0:72 / /dev rw,nosuid - tmpfs tmpfs rw,size=65536k,mode=755
503 502 0:73 / /dev/shm rw,nosuid,nodev,noexec,relatime - tmpfs shm rw,size=65536k
504 500 8:1 /var/lib/docker/containers/x/resolv.conf /etc/resolv.conf rw,relatime - ext4 /dev/sda1 rw
505 500 8:1 /var/lib/docker/containers/x/hostname /etc/hostname rw,relatime - ext4 /dev/sda1 rw
506 500 8:1 /var/lib/docker/containers/x/hosts /etc/hosts rw,relatime - ext4 /dev/sda1 rw
507 500 8:1 /srv/app-data /data rw,relatime - ext4 /dev/sda1 rw
`

func TestDiscoverLocalFS(t *testing.T) {
	host, err := parseMountInfo(hostMounts)
	if err != nil {
		t.Fatal(err)
	}
	container, err := parseMountInfo(containerMounts)
	if err != nil {
		t.Fatal(err)
	}
	line := func(id int, dev, point, fsType string) string {
		return fmt.Sprintf("%d 1 %s / %s rw,relatime - %s src rw\n", id, dev, point, fsType)
	}
	parse := func(s string) []mountEntry {
		e, err := parseMountInfo(s)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	var many strings.Builder
	for i := 0; i < maxLocalFS+6; i++ {
		many.WriteString(line(i, fmt.Sprintf("9:%d", i), fmt.Sprintf("/srv/d%03d", i), "ext4"))
	}
	for _, tc := range []struct {
		name       string
		entries    []mountEntry
		configured []string
		want       []string
		more       int
	}{
		{"default mount", host, []string{"/"}, []string{"/boot", "/boot/efi", "/data", "/dev/shm", "/run"}, 0},
		{"no configured mounts", host, nil, []string{"/", "/boot", "/boot/efi", "/data", "/dev/shm", "/run"}, 0},
		{"configured path inside a mount", host, []string{"/var/log"}, []string{"/boot", "/boot/efi", "/data", "/dev/shm", "/run"}, 0},
		{"configured data volume", host, []string{"/", "/data"}, []string{"/boot", "/boot/efi", "/dev/shm", "/run"}, 0},
		{"configured path below a nested mount", host, []string{"/boot/efi/EFI"}, []string{"/", "/boot", "/data", "/dev/shm", "/run"}, 0},
		{"container", container, []string{"/"}, []string{"/data", "/dev/shm"}, 0},
		{"stacked mount, top is overlay", parse(line(1, "8:1", "/", "ext4") + line(2, "8:5", "/srv", "ext4") + line(3, "0:9", "/srv", "overlay")), []string{"/"}, nil, 0},
		{"one point per device, the shortest", parse(line(1, "8:1", "/", "ext4") + line(2, "8:5", "/srv/b", "ext4") + line(3, "8:5", "/data", "ext4") + line(4, "8:6", "/x/b", "xfs") + line(5, "8:6", "/x/a", "xfs")), []string{"/"}, []string{"/data", "/x/a"}, 0},
		{"escaped mount point", parse(line(1, "8:1", "/", "ext4") + line(2, "8:5", `/mnt/my\040disk`, "ext4")), []string{"/"}, []string{"/mnt/my disk"}, 0},
		{"bounded", parse(many.String()), nil, nil, 6},
	} {
		got, more := discoverLocalFS(tc.entries, tc.configured)
		if tc.name == "bounded" {
			if len(got) != maxLocalFS || got[0] != "/srv/d000" || more != tc.more {
				t.Errorf("%s: %d points, first %q, more %d", tc.name, len(got), got[0], more)
			}
			continue
		}
		if !reflect.DeepEqual(got, tc.want) || more != tc.more {
			t.Errorf("%s: got %q (+%d), want %q", tc.name, got, more, tc.want)
		}
	}
}

// fsFixture is a Linux system whose mount table lists the points as ext4
// filesystems, each on its own device, below an ext4 root; statfs answers from
// stats, and a point without stats returns err.
func fsFixture(stats map[string]fsStats, err error, points ...string) sysEnv {
	var b strings.Builder
	b.WriteString("1 0 8:0 / / rw,relatime - ext4 /dev/sda rw\n")
	for i, p := range points {
		fmt.Fprintf(&b, "%d 1 8:%d / %s rw,relatime - ext4 /dev/sd%d rw\n", i+2, i+1, p, i+1)
	}
	e := fixtureEnv(map[string]string{"proc/self/mountinfo": b.String()})
	e.statfs = func(p string) (fsStats, error) {
		if s, ok := stats[p]; ok {
			return s, nil
		}
		return fsStats{}, err
	}
	return e
}

// used builds counters for a filesystem with the share of 1000 blocks and
// 1000 inodes in use.
func used(blocks, inodes uint64) fsStats {
	return fsStats{Blocks: 1000, Bfree: 1000 - blocks, Bavail: 1000 - blocks, Files: 1000, Ffree: 1000 - inodes}
}

func TestLocalFilesystems(t *testing.T) {
	c := DefaultConfig()
	denied := &fs.PathError{Op: "statfs", Path: "/a", Err: fs.ErrPermission}
	for _, tc := range []struct {
		name   string
		env    sysEnv
		status Status
		value  string
		reason string
		items  []string
	}{
		{"all below threshold", fsFixture(map[string]fsStats{"/boot": used(450, 3), "/data": used(100, 10)}, nil, "/data", "/boot"), Pass, "2 checked, fullest 45.0%", "",
			[]string{"/boot: 45.0% used, inodes 0.3%", "/data: 10.0% used, inodes 1.0%"}},
		{"failure and warning listed first", fsFixture(map[string]fsStats{"/a": used(100, 1), "/b": used(850, 1), "/c": used(960, 1)}, nil, "/a", "/b", "/c"), Fail, "2 of 3 over threshold", "",
			[]string{"/c: 96.0% used, inodes 0.1%", "/b: 85.0% used, inodes 0.1%", "/a: 10.0% used, inodes 0.1%"}},
		{"warning only", fsFixture(map[string]fsStats{"/a": used(800, 1)}, nil, "/a"), Warn, "1 of 1 over threshold", "", nil},
		{"inodes exhausted", fsFixture(map[string]fsStats{"/a": used(100, 990)}, nil, "/a"), Fail, "1 of 1 over threshold", "", []string{"/a: 10.0% used, inodes 99.0%"}},
		{"judged as displayed", fsFixture(map[string]fsStats{"/a": {Blocks: 10000, Bfree: 2004, Bavail: 2004, Files: 10, Ffree: 9}}, nil, "/a"), Warn, "1 of 1 over threshold", "", []string{"/a: 80.0% used, inodes 10.0%"}},
		{"no inode limit", fsFixture(map[string]fsStats{"/a": {Blocks: 100, Bfree: 50, Bavail: 50}}, nil, "/a"), Pass, "1 checked, fullest 50.0%", "", []string{"/a: 50.0% used, inodes n/a"}},
		{"invalid counters", fsFixture(map[string]fsStats{"/a": {Blocks: 0, Files: 10, Ffree: 5}}, nil, "/a"), Unknown, "1 of 1 not established", "", []string{"/a: capacity invalid, inodes 50.0%"}},
		{"statfs denied", fsFixture(nil, denied, "/a"), Unknown, "1 of 1 not established", reasonAccess, []string{"/a: not established (access denied)"}},
		{"statfs failed beside a failure", fsFixture(map[string]fsStats{"/b": used(990, 1)}, errors.New("io error"), "/a", "/b"), Fail, "1 of 2 over threshold", "",
			[]string{"/b: 99.0% used, inodes 0.1%", "/a: not established (source unavailable or unexpected)"}},
		{"nothing besides the root", fsFixture(nil, nil), Pass, "none", "", nil},
	} {
		r := localFilesystems(context.Background(), tc.env, c, make(chan struct{}, maxStatfs))
		if r.Status != tc.status || r.Value != tc.value || r.Reason != tc.reason || r.Detail == "" || r.NextStep == "" {
			t.Errorf("%s: %+v", tc.name, r)
		}
		if tc.items != nil && !reflect.DeepEqual(r.Items, tc.items) {
			t.Errorf("%s: items %q", tc.name, r.Items)
		}
		if r.Status == Fail || r.Status == Warn {
			if r.NextStep != localFSNextStep || !strings.Contains(r.Threshold, "WARN >= 80%") {
				t.Errorf("%s: next step %q, threshold %q", tc.name, r.NextStep, r.Threshold)
			}
		}
	}
	// The mount table itself.
	mounts := func(s string) sysEnv { return fixtureEnv(map[string]string{"proc/self/mountinfo": s}) }
	for _, tc := range []struct {
		name   string
		env    sysEnv
		detail string
		reason string
	}{
		{"missing", fixtureEnv(nil), "Cannot read the current mount table.", ""},
		{"denied", deny(mounts(hostMounts), "proc/self/mountinfo"), "Permission was denied.", reasonAccess},
		{"malformed", mounts("25 1 8:1 / / rw\n"), "Unexpected mount table format.", ""},
	} {
		r := localFilesystems(context.Background(), tc.env, c, nil)
		if r.Status != Unknown || !strings.Contains(r.Detail, tc.detail) || r.Reason != tc.reason || r.NextStep != localFSUnknownNextStep {
			t.Errorf("mount table %s: %+v", tc.name, r)
		}
	}
}

// A filesystem that never answers ends the check at its deadline; what was
// measured meanwhile is kept.
func TestLocalFilesystemsDeadline(t *testing.T) {
	c := DefaultConfig()
	release := make(chan struct{})
	defer close(release)
	stuck := func(stats map[string]fsStats, points ...string) sysEnv {
		e := fsFixture(stats, nil, points...)
		answer := e.statfs
		e.statfs = func(p string) (fsStats, error) {
			if p == "/stuck" {
				<-release
			}
			return answer(p)
		}
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	r := localFilesystems(ctx, stuck(map[string]fsStats{"/ok": used(10, 1)}, "/ok", "/stuck"), c, make(chan struct{}, maxStatfs))
	if time.Since(start) > 2*time.Second {
		t.Fatalf("stalled filesystem held the check for %v", time.Since(start))
	}
	if r.Status != Unknown || r.Reason != reasonTimeout || !r.interrupted || r.NextStep != stalledFSNextStep || !strings.Contains(r.Detail, "deadline") {
		t.Errorf("stalled: %+v", r)
	}
	if want := []string{"/stuck: not established (timed out)", "/ok: 1.0% used, inodes 0.1%"}; !reflect.DeepEqual(r.Items, want) {
		t.Errorf("stalled items %q", r.Items)
	}
	ctx2, cancel2 := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel2()
	r = localFilesystems(ctx2, stuck(map[string]fsStats{"/full": used(990, 1)}, "/full", "/stuck"), c, make(chan struct{}, maxStatfs))
	if r.Status != Fail || r.interrupted || !strings.Contains(r.Detail, "1 could not be fully measured") {
		t.Errorf("stalled beside a failure: %+v", r)
	}
}

// statfs calls in flight never exceed the shared slots, and once stalled
// mounts hold every slot no further call is made.
func TestStatfsSlots(t *testing.T) {
	c := DefaultConfig()
	var inFlight, peak atomic.Int32
	var points []string
	stats := map[string]fsStats{}
	for i := 0; i < 10; i++ {
		p := fmt.Sprintf("/srv/d%d", i)
		points = append(points, p)
		stats[p] = used(10, 1)
	}
	e := fsFixture(stats, nil, points...)
	answer := e.statfs
	var mu sync.Mutex
	e.statfs = func(p string) (fsStats, error) {
		n := inFlight.Add(1)
		mu.Lock()
		if n > peak.Load() {
			peak.Store(n)
		}
		mu.Unlock()
		time.Sleep(5 * time.Millisecond)
		inFlight.Add(-1)
		return answer(p)
	}
	if r := localFilesystems(context.Background(), e, c, make(chan struct{}, maxStatfs)); r.Status != Pass || r.Value != "10 checked, fullest 1.0%" {
		t.Fatalf("bounded run: %+v", r)
	}
	if p := peak.Load(); p < 1 || p > maxStatfs {
		t.Fatalf("peak statfs calls in flight: %d", p)
	}

	// Two configured NFS mounts are stalled and hold both slots.
	release := make(chan struct{})
	defer close(release)
	slots := make(chan struct{}, maxStatfs)
	var calls atomic.Int32
	for _, m := range []string{"/mnt/nfs1", "/mnt/nfs2"} {
		p := &fsProbe{mount: m, slots: slots, stat: func(string) (fsStats, error) { <-release; return fsStats{}, nil }}
		p.start()
	}
	deadline := time.Now().Add(2 * time.Second)
	for len(slots) < maxStatfs && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	e = fsFixture(map[string]fsStats{"/data": used(10, 1)}, nil, "/data")
	answer = e.statfs
	e.statfs = func(p string) (fsStats, error) { calls.Add(1); return answer(p) }
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if r := localFilesystems(ctx, e, c, slots); r.Status != Unknown || r.Reason != reasonTimeout || calls.Load() != 0 {
		t.Fatalf("slots held by stalled mounts: %+v calls=%d", r, calls.Load())
	}
}

// Discovered mount points are private: they appear only in Items, which
// redaction removes, never in the value or interpretation.
func TestLocalFilesystemsRedaction(t *testing.T) {
	e := fsFixture(map[string]fsStats{"/srv/customer-alpha": used(990, 1), "/srv/customer-beta": used(100, 1)}, errors.New("io"), "/srv/customer-alpha", "/srv/customer-beta", "/srv/customer-gamma")
	r := localFilesystems(context.Background(), e, DefaultConfig(), nil)
	r.ID = idLocalFS
	if r.Status != Fail || len(r.Items) != 3 {
		t.Fatalf("fixture: %+v", r)
	}
	b, err := json.Marshal(RedactLabels(Report{Host: "h", Checks: []Check{r}}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "customer") || !strings.Contains(string(b), labelLocalFS) {
		t.Fatalf("redacted report: %s", b)
	}
}

// A collection checks the discovered filesystems but not the configured root
// a second time.
func TestCollectDiscoversFilesystems(t *testing.T) {
	e := fsFixture(map[string]fsStats{"/": used(500, 1), "/data": used(970, 1)}, nil, "/data")
	r, err := collect(context.Background(), DefaultConfig(), e)
	if err != nil {
		t.Fatal(err)
	}
	ch := r.Checks[checkIndex(t, r, idLocalFS)]
	if ch.Status != Fail || !reflect.DeepEqual(ch.Items, []string{"/data: 97.0% used, inodes 0.1%"}) {
		t.Fatalf("discovered: %+v", ch)
	}
	if root := r.Checks[checkIndex(t, r, idCapacity)]; root.Name != "/" || root.Value != "50.0%" {
		t.Fatalf("configured root: %+v", root)
	}
	if r.Focus == nil || r.Focus.Area != "Storage" {
		t.Fatalf("focus: %+v", r.Focus)
	}
}
