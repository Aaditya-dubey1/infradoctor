package doctor

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// unescapeMount decodes the octal escapes (\040 for a space) that the kernel
// and fstab use in mount point fields.
func unescapeMount(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+4 <= len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func hasOption(options, name string) bool {
	for _, o := range strings.Split(options, ",") {
		if o == name {
			return true
		}
	}
	return false
}

// mountEntry is one line of /proc/self/mountinfo.
type mountEntry struct {
	dev    string // major:minor of the mounted filesystem
	point  string // mount point, unescaped
	fsType string
	ro     bool
}

// parseMountInfo reads /proc/self/mountinfo in mount order.
//
// A mount is read-only when either its per-mount options or its superblock
// options say ro. Both are needed: when ext4 remounts itself read-only after
// an error (errors=remount-ro) only the superblock becomes read-only, and the
// per-mount field still shows rw.
func parseMountInfo(in string) ([]mountEntry, error) {
	var out []mountEntry
	for _, line := range strings.Split(in, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		f := strings.Fields(line)
		sep := -1
		for i := 6; i < len(f); i++ {
			if f[i] == "-" {
				sep = i
				break
			}
		}
		// Fields after the separator: filesystem type, source, superblock options.
		if len(f) < 10 || sep < 0 || len(f) < sep+4 || !strings.HasPrefix(f[4], "/") {
			return nil, errors.New("invalid mountinfo line")
		}
		out = append(out, mountEntry{
			dev:    f[2],
			point:  unescapeMount(f[4]),
			fsType: f[sep+1],
			ro:     hasOption(f[5], "ro") || hasOption(f[sep+3], "ro"),
		})
	}
	if len(out) == 0 {
		return nil, errors.New("no mounts")
	}
	return out, nil
}

// mountStates maps each mount point to whether it is mounted read-only. When
// mounts are stacked, the later (top) mount wins.
func mountStates(in string) (map[string]bool, error) {
	entries, err := parseMountInfo(in)
	if err != nil {
		return nil, err
	}
	m := map[string]bool{}
	for _, e := range entries {
		m[e.point] = e.ro
	}
	return m, nil
}

// fstabReadWrite returns the fstab mount points expected to be read-write.
// Swap, read-only media and entries configured "ro" are excluded.
func fstabReadWrite(in string) ([]string, error) {
	var out []string
	for _, line := range strings.Split(in, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 4 {
			return nil, errors.New("invalid fstab line")
		}
		mount, fsType, opts := unescapeMount(f[1]), f[2], f[3]
		switch fsType {
		case "swap", "iso9660", "udf", "squashfs", "cdfs":
			continue
		}
		if !path.IsAbs(mount) || hasOption(opts, "ro") {
			continue
		}
		out = append(out, path.Clean(mount))
	}
	return out, nil
}

func readOnlyMounts(e sysEnv) Check {
	if r, ok := e.linuxOnly(labelReadOnly, "Storage"); ok {
		return r
	}
	unknown := func(err error, detail string) Check {
		r := unreadable(labelReadOnly, "Storage", err, detail)
		r.NextStep = "List read-only mounts with findmnt -O ro and check the kernel log (journalctl -k) for remount messages."
		return r
	}
	fstab, err := e.read("etc/fstab")
	if errors.Is(err, fs.ErrNotExist) {
		return unknown(nil, "No /etc/fstab to compare with the current mounts, so intended read-only mounts cannot be told apart from failures.")
	}
	if err != nil {
		return unknown(err, "Cannot read /etc/fstab.")
	}
	info, err := e.read("proc/self/mountinfo")
	if err != nil {
		return unknown(err, "Cannot read the current mount table.")
	}
	expected, err1 := fstabReadWrite(string(fstab))
	states, err2 := mountStates(string(info))
	if err1 != nil || err2 != nil {
		return unknown(nil, "Unexpected /etc/fstab or mount table format.")
	}
	var bad []string
	checked := 0
	for _, mp := range expected {
		ro, mounted := states[mp]
		if !mounted {
			continue
		}
		checked++
		if ro {
			bad = append(bad, mp)
		}
	}
	if len(bad) > 0 {
		r := result(labelReadOnly, "Storage", Fail, fmt.Sprintf("%d read-only", len(bad)), fmt.Sprintf("%d of %d filesystems configured read-write in /etc/fstab are mounted read-only. The kernel remounts a filesystem read-only after I/O or filesystem errors.", len(bad), checked))
		r.Items = capItems(bad)
		r.NextStep = "Check the kernel log (journalctl -k) for I/O or filesystem errors on these devices before remounting or rebooting; forcing a remount on a failing disk can lose data."
		return r
	}
	if checked == 0 {
		return result(labelReadOnly, "Storage", Pass, "none", "No filesystem configured read-write in /etc/fstab is currently mounted.")
	}
	if checked == 1 {
		return result(labelReadOnly, "Storage", Pass, "none", "The 1 filesystem configured read-write in /etc/fstab that is mounted is read-write.")
	}
	return result(labelReadOnly, "Storage", Pass, "none", fmt.Sprintf("The %d filesystems configured read-write in /etc/fstab that are mounted are all read-write.", checked))
}

type mdArray struct {
	name, level, counts, members string
	active, degraded, rebuilding bool
}

var mdStatus = regexp.MustCompile(`\[(\d+)/(\d+)\] \[([U_]+)\]`)

// parseMDStat reads /proc/mdstat array blocks: a header line such as
// "md0 : active raid1 sdb1[1] sda1[0]" followed by indented status lines.
func parseMDStat(in string) ([]mdArray, error) {
	var arrays []mdArray
	var cur *mdArray
	for _, line := range strings.Split(in, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case trimmed == "" || strings.HasPrefix(trimmed, "Personalities") || strings.HasPrefix(trimmed, "unused devices"):
			cur = nil
		case strings.HasPrefix(line, "md"):
			name, rest, ok := strings.Cut(line, " : ")
			f := strings.Fields(rest)
			if !ok || len(f) == 0 || (f[0] != "active" && f[0] != "inactive") || strings.ContainsAny(name, " \t") {
				return nil, errors.New("invalid md array header")
			}
			a := mdArray{name: name, active: f[0] == "active"}
			// The level follows the state and optional flags such as
			// "(auto-read-only)"; inactive arrays list member devices
			// ("sdb1[1](S)") with no level.
			for _, tok := range f[1:] {
				if strings.HasPrefix(tok, "(") {
					continue
				}
				if !strings.Contains(tok, "[") {
					a.level = tok
				}
				break
			}
			arrays = append(arrays, a)
			cur = &arrays[len(arrays)-1]
		case cur != nil:
			if m := mdStatus.FindStringSubmatch(trimmed); m != nil {
				want, _ := strconv.Atoi(m[1])
				have, _ := strconv.Atoi(m[2])
				cur.counts = "[" + m[1] + "/" + m[2] + "]"
				cur.members = "[" + m[3] + "]"
				cur.degraded = have < want || strings.Contains(m[3], "_")
			}
			for _, op := range []string{"recovery", "resync", "reshape"} {
				if strings.Contains(trimmed, op+" =") || strings.Contains(trimmed, op+"=") {
					cur.rebuilding = true
				}
			}
		}
	}
	return arrays, nil
}

func softwareRAID(e sysEnv) Check {
	if r, ok := e.linuxOnly(labelRAID, "Storage"); ok {
		return r
	}
	b, err := e.read("proc/mdstat")
	if errors.Is(err, fs.ErrNotExist) {
		return result(labelRAID, "Storage", Pass, "no arrays", "The md RAID driver is not loaded, so there are no software RAID arrays.")
	}
	unknown := func(err error, detail string) Check {
		r := unreadable(labelRAID, "Storage", err, detail)
		r.NextStep = "Check array state with cat /proc/mdstat and mdadm --detail --scan."
		return r
	}
	if err != nil {
		return unknown(err, "Cannot read /proc/mdstat.")
	}
	arrays, err := parseMDStat(string(b))
	if err != nil {
		return unknown(nil, "Unexpected /proc/mdstat format.")
	}
	if len(arrays) == 0 {
		return result(labelRAID, "Storage", Pass, "no arrays", "No Linux software RAID arrays are configured.")
	}
	var items []string
	broken, rebuilding := 0, 0
	for _, a := range arrays {
		state := "healthy"
		switch {
		case !a.active:
			state, broken = "inactive", broken+1
		case a.degraded:
			state, broken = "degraded", broken+1
		case a.rebuilding:
			state, rebuilding = "rebuilding", rebuilding+1
		}
		if a.degraded && a.rebuilding {
			state = "degraded, rebuilding"
		}
		items = append(items, a.name+": "+strings.Join(strings.Fields(strings.Join([]string{state, a.level, a.counts, a.members}, " ")), " "))
	}
	switch {
	case broken > 0:
		r := result(labelRAID, "Storage", Fail, fmt.Sprintf("%d degraded", broken), fmt.Sprintf("%d of %d software RAID arrays are degraded or inactive; another disk failure can lose data.", broken, len(arrays)))
		r.Items = capItems(items)
		r.NextStep = "Identify the failed member with mdadm --detail and replace it; confirm backups before starting a rebuild."
		return r
	case rebuilding > 0:
		r := result(labelRAID, "Storage", Warn, "rebuilding", fmt.Sprintf("%d of %d software RAID arrays are rebuilding or resynchronizing; redundancy is reduced until they finish.", rebuilding, len(arrays)))
		r.Items = capItems(items)
		r.NextStep = "Let the rebuild finish and watch /proc/mdstat; avoid disk changes and heavy I/O meanwhile."
		return r
	}
	detail := fmt.Sprintf("The %d software RAID arrays are all active with every member in sync.", len(arrays))
	if len(arrays) == 1 {
		detail = "The software RAID array is active with every member in sync."
	}
	r := result(labelRAID, "Storage", Pass, fmt.Sprintf("%d healthy", len(arrays)), detail)
	r.Items = capItems(items)
	return r
}
