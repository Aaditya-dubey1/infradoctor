package doctor

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"sort"
	"strings"
)

// localFSTypes are filesystems backed by local block devices. Every other type
// is skipped: statfs on a network or FUSE mount can hang, autofs would trigger
// a mount, image filesystems such as squashfs are always full, and pseudo
// filesystems have no capacity to run out of.
var localFSTypes = map[string]bool{
	"ext2": true, "ext3": true, "ext4": true, "xfs": true, "btrfs": true, "zfs": true,
	"f2fs": true, "jfs": true, "reiserfs": true, "bcachefs": true, "nilfs2": true,
	"vfat": true, "exfat": true, "ntfs": true, "ntfs3": true, "hfsplus": true,
}

// tmpfsPoints are memory filesystems whose exhaustion breaks the system: a full
// /run stops services from starting, a full /tmp or /dev/shm breaks
// applications. Other tmpfs mounts, such as per-user or per-pod ones, are skipped.
var tmpfsPoints = map[string]bool{"/run": true, "/tmp": true, "/dev/shm": true}

// maxLocalFS bounds the filesystems one collection observes.
const maxLocalFS = 64

// skippedPoint reports mount points that are never a filesystem to watch:
// kernel interfaces, and files a container runtime bind-mounts from the host
// (/etc/hosts, /etc/resolv.conf).
func skippedPoint(p string) bool {
	if p == "/dev/shm" {
		return false
	}
	for _, dir := range []string{"/proc", "/sys", "/dev", "/etc"} {
		if p == dir || strings.HasPrefix(p, dir+"/") {
			return true
		}
	}
	return false
}

func within(p, dir string) bool {
	return dir == "/" || p == dir || strings.HasPrefix(p, dir+"/")
}

// discoverLocalFS selects the local filesystems that no configured mount
// covers: the top mount at each point, local types only, and one mount point
// per device, the shortest, so bind mounts of a filesystem are observed once.
// It returns them sorted by path, at most maxLocalFS, and how many were left out.
func discoverLocalFS(entries []mountEntry, configured []string) (points []string, more int) {
	top := map[string]mountEntry{}
	for _, e := range entries {
		top[e.point] = e
	}
	// A configured path covers the filesystem it lives on, even when the path
	// is not a mount point itself.
	covered := map[string]bool{}
	for _, m := range configured {
		best := ""
		for p := range top {
			if within(m, p) && len(p) > len(best) {
				best = p
			}
		}
		if best != "" {
			covered[top[best].dev] = true
		}
	}
	byDev := map[string]string{}
	for p, e := range top {
		local := localFSTypes[e.fsType] || (e.fsType == "tmpfs" && tmpfsPoints[p])
		if !local || skippedPoint(p) || covered[e.dev] {
			continue
		}
		if cur, ok := byDev[e.dev]; !ok || len(p) < len(cur) || (len(p) == len(cur) && p < cur) {
			byDev[e.dev] = p
		}
	}
	for _, p := range byDev {
		points = append(points, p)
	}
	sort.Strings(points)
	if len(points) > maxLocalFS {
		return points[:maxLocalFS], len(points) - maxLocalFS
	}
	return points, 0
}

// fsObservation is the state of one discovered filesystem.
type fsObservation struct {
	point          string
	status         Status
	capacity       string // "45.0% used", or why it is missing
	inodes         string
	capacityShown  float64
	notEstablished string // reason, when the statfs call gave no answer
}

var statusRank = map[Status]int{Pass: 0, Unknown: 1, Warn: 2, Fail: 3}

func worse(a, b Status) Status {
	if statusRank[b] > statusRank[a] {
		return b
	}
	return a
}

// statfsReason maps a failed statfs wait to an unknown reason.
func statfsReason(ctx context.Context, err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded):
		return reasonTimeout
	case errors.Is(err, context.Canceled):
		return reasonCanceled
	case errors.Is(err, errInternal):
		return reasonInternal
	case errors.Is(err, errFSUnsupported):
		return reasonUnsupported
	case errors.Is(err, fs.ErrPermission):
		return reasonAccess
	}
	return reasonUnavailable
}

func observeFS(ctx context.Context, point string, s fsStats, err error, c Config) fsObservation {
	o := fsObservation{point: point}
	if err != nil {
		o.status, o.notEstablished = Unknown, statfsReason(ctx, err)
		return o
	}
	o.status = Pass
	if pct, err := filesystemPercent(s.Blocks, s.Bfree, s.Bavail); err != nil {
		o.status, o.capacity = Unknown, "capacity invalid"
	} else {
		o.capacityShown = math.Round(pct*10) / 10
		o.status = percentStatus(o.capacityShown, c)
		o.capacity = fmt.Sprintf("%.1f%% used", o.capacityShown)
	}
	switch ip, err := inodePercent(s.Files, s.Ffree); {
	case errors.Is(err, errNoInodeLimit):
		o.inodes = "inodes n/a"
	case err != nil:
		o.status, o.inodes = worse(o.status, Unknown), "inodes invalid"
	default:
		shown := math.Round(ip*10) / 10
		o.status = worse(o.status, percentStatus(shown, c))
		o.inodes = fmt.Sprintf("inodes %.1f%%", shown)
	}
	return o
}

func (o fsObservation) item() string {
	if o.notEstablished != "" {
		return o.point + ": not established (" + reasonLabel(o.notEstablished) + ")"
	}
	return o.point + ": " + o.capacity + ", " + o.inodes
}

const (
	localFSNextStep        = "For capacity, find what grew with du -xh --max-depth=1 on the listed mount; for inodes, look for directories holding many small files (df -i). Do not delete data without review."
	localFSUnknownNextStep = "Check the listed filesystems with df -h and df -i, and the kernel log (journalctl -k) for storage errors."
)

// localFilesystems observes the capacity and inodes of every local filesystem
// that the configured mounts do not cover, and reports them as one result.
// Paths appear only in Items, which redaction removes.
func localFilesystems(ctx context.Context, e sysEnv, c Config, slots chan struct{}) Check {
	name := labelLocalFS
	if r, ok := e.linuxOnly(name, "Storage"); ok {
		return r
	}
	b, err := e.read("proc/self/mountinfo")
	if err != nil {
		r := unreadable(name, "Storage", err, "Cannot read the current mount table.")
		r.NextStep = localFSUnknownNextStep
		return r
	}
	entries, err := parseMountInfo(string(b))
	if err != nil {
		r := result(name, "Storage", Unknown, "—", "Unexpected mount table format.")
		r.NextStep = localFSUnknownNextStep
		return r
	}
	points, more := discoverLocalFS(entries, c.Mounts)
	if len(points) == 0 {
		return result(name, "Storage", Pass, "none", "No local disk filesystems besides the configured mounts. Network, pseudo and automount filesystems are not checked.")
	}
	// Start every probe first: they queue for the shared statfs slots, so a
	// stalled filesystem delays only the calls behind it, never the deadline.
	probes := make([]*fsProbe, len(points))
	for i, p := range points {
		probes[i] = e.probe(p, slots)
		probes[i].start()
	}
	obs := make([]fsObservation, len(points))
	counts := map[Status]int{}
	fullest := 0.0
	for i, p := range probes {
		s, err := p.wait(ctx)
		obs[i] = observeFS(ctx, points[i], s, err, c)
		counts[obs[i].status]++
		fullest = math.Max(fullest, obs[i].capacityShown)
	}
	sorted := append([]fsObservation(nil), obs...)
	sort.SliceStable(sorted, func(i, j int) bool { return statusRank[sorted[i].status] > statusRank[sorted[j].status] })
	var items []string
	for _, o := range sorted {
		items = append(items, o.item())
	}
	total := len(obs)
	filesystems := func(n int) string {
		if n == 1 {
			return "1 local filesystem"
		}
		return fmt.Sprintf("%d local filesystems", n)
	}
	var r Check
	switch bad := counts[Fail] + counts[Warn]; {
	case bad > 0:
		status := Warn
		if counts[Fail] > 0 {
			status = Fail
		}
		r = result(name, "Storage", status, fmt.Sprintf("%d of %d over threshold", bad, total), fmt.Sprintf("%d of %s outside the configured mounts %s at or above the warning threshold for capacity or inodes.", bad, filesystems(total), plural(bad, "is", "are")))
		if counts[Unknown] > 0 {
			r.Detail += fmt.Sprintf(" %d could not be fully measured.", counts[Unknown])
		}
		r.NextStep = localFSNextStep
	case counts[Unknown] > 0:
		r = result(name, "Storage", Unknown, fmt.Sprintf("%d of %d not established", counts[Unknown], total), fmt.Sprintf("%d of %s outside the configured mounts could not be fully measured; the rest are below the warning threshold.", counts[Unknown], filesystems(total)))
		r.NextStep = localFSUnknownNextStep
		for _, o := range obs {
			if o.notEstablished != "" {
				r.Reason = o.notEstablished
				break
			}
		}
		if r.Reason == reasonTimeout {
			r.Detail += " A filesystem did not answer within the per-check deadline, or stalled mounts held every statfs slot."
			r.NextStep = stalledFSNextStep
		}
		r.interrupted = ctx.Err() != nil
	default:
		detail := fmt.Sprintf("All %s outside the configured mounts are below the warning threshold for capacity and inodes.", filesystems(total))
		if total == 1 {
			detail = "The 1 local filesystem outside the configured mounts is below the warning threshold for capacity and inodes."
		}
		r = result(name, "Storage", Pass, fmt.Sprintf("%d checked, fullest %.1f%%", total, fullest), detail)
	}
	if more > 0 {
		r.Detail += fmt.Sprintf(" %d more were not checked: at most %d are observed per run.", more, maxLocalFS)
	}
	r.Threshold = fmt.Sprintf("WARN >= %g%%; FAIL >= %g%%, capacity or inodes, per filesystem", c.WarnPercent, c.FailPercent)
	r.Items = capItems(items)
	return r
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
