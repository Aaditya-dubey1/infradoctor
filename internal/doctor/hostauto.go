package doctor

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"strconv"
	"strings"
	"unicode"
)

// swapUsage reads SwapTotal and SwapFree (kB) from /proc/meminfo text.
func swapUsage(in string) (total, free uint64, err error) {
	seen := map[string]bool{}
	sc := bufio.NewScanner(strings.NewReader(in))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 0 || (f[0] != "SwapTotal:" && f[0] != "SwapFree:") {
			continue
		}
		if len(f) != 3 || f[2] != "kB" || seen[f[0]] {
			return 0, 0, errors.New("invalid swap counter format")
		}
		seen[f[0]] = true
		v, err := strconv.ParseUint(f[1], 10, 64)
		if err != nil {
			return 0, 0, err
		}
		if f[0] == "SwapTotal:" {
			total = v
		} else {
			free = v
		}
	}
	if err := sc.Err(); err != nil {
		return 0, 0, err
	}
	if !seen["SwapTotal:"] || !seen["SwapFree:"] || free > total {
		return 0, 0, errors.New("invalid swap counters")
	}
	return total, free, nil
}

// formatKB renders a kB counter in binary units with one decimal.
func formatKB(kb uint64) string {
	v := float64(kb)
	for _, unit := range []string{"KiB", "MiB", "GiB", "TiB"} {
		if v < 1024 || unit == "TiB" {
			return fmt.Sprintf("%.1f %s", v, unit)
		}
		v /= 1024
	}
	return ""
}

func swap(e sysEnv, c Config) Check {
	if r, ok := e.linuxOnly(labelSwap, "Host"); ok {
		return r
	}
	b, err := e.read("proc/meminfo")
	if err != nil {
		return unreadable(labelSwap, "Host", err, "Cannot read Linux memory counters.")
	}
	total, free, err := swapUsage(string(b))
	if err != nil {
		return result(labelSwap, "Host", Unknown, "—", "Swap counters unavailable or invalid.")
	}
	if total == 0 {
		return result(labelSwap, "Host", Pass, "none", "No swap space is configured.")
	}
	r := utilization(labelSwap, "Host", 100*float64(total-free)/float64(total), c, "Used share of "+formatKB(total)+" swap space.")
	if r.Status == Warn || r.Status == Fail {
		r.NextStep = "Check memory pressure and which processes hold swap (VmSwap in /proc/<pid>/status) before adding memory or swap."
	}
	return r
}

// counterValue finds "key value" in /proc/vmstat-style text.
func counterValue(in, key string) (v uint64, found bool, err error) {
	for _, line := range strings.Split(in, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 || f[0] != key {
			continue
		}
		if len(f) != 2 || found {
			return 0, false, errors.New("invalid counter line")
		}
		if v, err = strconv.ParseUint(f[1], 10, 64); err != nil {
			return 0, false, err
		}
		found = true
	}
	return v, found, nil
}

// uptimePhrase returns " (up 3 days)" from /proc/uptime, or "" when unknown.
func uptimePhrase(e sysEnv) string {
	b, err := e.read("proc/uptime")
	if err != nil {
		return ""
	}
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return ""
	}
	s, err := strconv.ParseFloat(f[0], 64)
	if err != nil || s < 0 || math.IsNaN(s) || math.IsInf(s, 0) {
		return ""
	}
	return " (up " + formatDuration(s) + ")"
}

func formatDuration(seconds float64) string {
	plural := func(n int, unit string) string {
		if n == 1 {
			return "1 " + unit
		}
		return strconv.Itoa(n) + " " + unit + "s"
	}
	switch {
	case seconds >= 86400:
		return plural(int(seconds/86400), "day")
	case seconds >= 3600:
		return plural(int(seconds/3600), "hour")
	default:
		return plural(int(seconds/60), "minute")
	}
}

func oomKills(e sysEnv) Check {
	if r, ok := e.linuxOnly(labelOOMKills, "Host"); ok {
		return r
	}
	b, err := e.read("proc/vmstat")
	if err != nil {
		return unreadable(labelOOMKills, "Host", err, "Cannot read kernel memory counters.")
	}
	n, found, err := counterValue(string(b), "oom_kill")
	if err != nil {
		return result(labelOOMKills, "Host", Unknown, "—", "Invalid kernel memory counters.")
	}
	if !found {
		r := result(labelOOMKills, "Host", Unknown, "—", "This kernel does not count OOM kills (Linux 4.13 or newer is needed).")
		r.Reason = reasonUnsupported
		return r
	}
	since := "since boot" + uptimePhrase(e)
	if n == 0 {
		return result(labelOOMKills, "Host", Pass, "0", "No process has been killed by the out-of-memory killer "+since+".")
	}
	noun := "processes"
	if n == 1 {
		noun = "process"
	}
	r := result(labelOOMKills, "Host", Warn, strconv.FormatUint(n, 10), fmt.Sprintf("%d %s killed by the kernel out-of-memory killer %s.", n, noun, since))
	r.NextStep = "Find which processes were killed in the kernel log (journalctl -k | grep -i 'out of memory'), then review memory limits and usage trends before resizing."
	return r
}

func timeSync(e sysEnv) Check {
	if r, ok := e.linuxOnly(labelTimeSync, "Host"); ok {
		return r
	}
	s, err := e.clock()
	if err != nil {
		return result(labelTimeSync, "Host", Unknown, "—", "Cannot query the kernel clock status.")
	}
	if s.synced {
		return result(labelTimeSync, "Host", Pass, "synchronized", fmt.Sprintf("A time service keeps the kernel clock synchronized; estimated error %.1f ms. This is the status timedatectl reports.", float64(s.estErrorUS)/1000))
	}
	r := result(labelTimeSync, "Host", Warn, "not synchronized", "No time service has synchronized the kernel clock. Clock drift breaks TLS validation, authentication and log correlation.")
	r.NextStep = "Check the time service with timedatectl and chronyc tracking (or ntpq -p) and confirm NTP servers are reachable; review before stepping the clock on a production host."
	return r
}

// compareVersions orders kernel release strings, comparing digit runs as
// numbers so 5.15.0-100 sorts after 5.15.0-91.
func compareVersions(a, b string) int {
	for a != "" && b != "" {
		ra, rb := rune(a[0]), rune(b[0])
		if unicode.IsDigit(ra) && unicode.IsDigit(rb) {
			na, nb := leadingDigits(a), leadingDigits(b)
			ta, tb := strings.TrimLeft(na, "0"), strings.TrimLeft(nb, "0")
			if len(ta) != len(tb) {
				return sign(len(ta) - len(tb))
			}
			if ta != tb {
				return strings.Compare(ta, tb)
			}
			a, b = a[len(na):], b[len(nb):]
			continue
		}
		if ra != rb {
			return sign(int(ra) - int(rb))
		}
		a, b = a[1:], b[1:]
	}
	return sign(len(a) - len(b))
}

func leadingDigits(s string) string {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return s[:i]
}

func sign(n int) int {
	switch {
	case n < 0:
		return -1
	case n > 0:
		return 1
	}
	return 0
}

// kernelFlavor is the build flavor of a release: the dash-separated segments
// from the first one without digits, such as "generic" in 5.15.0-91-generic or
// "cloud-amd64" in 6.1.0-18-cloud-amd64. Releases without one return "".
func kernelFlavor(release string) string {
	parts := strings.Split(release, "-")
	for i := 1; i < len(parts); i++ {
		if parts[i] != "" && !strings.ContainsAny(parts[i], "0123456789") {
			return strings.Join(parts[i:], "-")
		}
	}
	return ""
}

// newerKernel returns the newest installed release of the running kernel's
// flavor that is newer than the running release, or "".
func newerKernel(running string, installed []string) string {
	best := ""
	for _, v := range installed {
		if v == running || kernelFlavor(v) != kernelFlavor(running) || compareVersions(v, running) <= 0 {
			continue
		}
		if best == "" || compareVersions(v, best) > 0 {
			best = v
		}
	}
	return best
}

// installedKernels lists /lib/modules releases that have a module index.
func installedKernels(e sysEnv) ([]string, error) {
	entries, err := fs.ReadDir(e.fs, "lib/modules")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, d := range entries {
		if !d.IsDir() {
			continue
		}
		if ok, err := e.exists("lib/modules/" + d.Name() + "/modules.dep"); err == nil && ok {
			out = append(out, d.Name())
		}
	}
	return out, nil
}

func rebootRequired(e sysEnv) Check {
	if r, ok := e.linuxOnly(labelReboot, "Host"); ok {
		return r
	}
	const next = "Plan a reboot in a maintenance window so the updated kernel or libraries load; check which services the update affects first."
	flagged, err := e.exists("run/reboot-required")
	if err != nil {
		return unreadable(labelReboot, "Host", err, "Cannot check the distribution's reboot-required flag.")
	}
	if flagged {
		detail := "The distribution flags a pending reboot (/run/reboot-required)."
		if b, err := e.read("run/reboot-required.pkgs"); err == nil {
			if n := len(strings.Fields(string(b))); n > 0 {
				detail = fmt.Sprintf("The distribution flags a pending reboot (/run/reboot-required) for %d updated package(s).", n)
			}
		}
		r := result(labelReboot, "Host", Warn, "required", detail)
		r.NextStep = next
		return r
	}
	b, err := e.read("proc/sys/kernel/osrelease")
	running := strings.TrimSpace(string(b))
	if err != nil || running == "" {
		return result(labelReboot, "Host", Unknown, "—", "Cannot read the running kernel release.")
	}
	installed, err := installedKernels(e)
	if err != nil {
		return unreadable(labelReboot, "Host", err, "Cannot list installed kernels in /lib/modules.")
	}
	if v := newerKernel(running, installed); v != "" {
		r := result(labelReboot, "Host", Warn, "required", fmt.Sprintf("Kernel %s is installed but %s is running; the newer kernel loads only after a reboot.", v, running))
		r.NextStep = next
		return r
	}
	return result(labelReboot, "Host", Pass, "not required", fmt.Sprintf("No reboot-required flag, and the running kernel %s is the newest installed. Library updates that need a restart are not detected on every distribution.", running))
}

// taintFlags follows the kernel's admin-guide/tainted-kernels documentation.
// Flags marked problem indicate a fault since boot; the rest are informational.
var taintFlags = []struct {
	letter, meaning string
	problem         bool
}{
	{"P", "proprietary module loaded", false},
	{"F", "module force-loaded", false},
	{"S", "running on an out-of-specification system", false},
	{"R", "module force-unloaded", false},
	{"M", "machine check exception (hardware error)", true},
	{"B", "bad page referenced or unexpected page flags", true},
	{"U", "taint requested by userspace", false},
	{"D", "kernel died recently (oops or BUG)", true},
	{"A", "ACPI table overridden", false},
	{"W", "kernel issued a warning", true},
	{"C", "staging driver loaded", false},
	{"I", "firmware bug workaround applied", false},
	{"O", "out-of-tree module loaded", false},
	{"E", "unsigned module loaded", false},
	{"L", "soft lockup occurred", true},
	{"K", "kernel live-patched", false},
	{"X", "auxiliary taint", false},
	{"T", "built with struct randomization", false},
	{"N", "in-kernel test run", false},
}

// decodeTaint splits a taint bitmask into problem and informational flags.
func decodeTaint(v uint64) (letters string, problems, info []string) {
	for bit := 0; bit < 64; bit++ {
		if v&(1<<uint(bit)) == 0 {
			continue
		}
		if bit < len(taintFlags) {
			f := taintFlags[bit]
			letters += f.letter
			item := f.letter + " (" + f.meaning + ")"
			if f.problem {
				problems = append(problems, item)
			} else {
				info = append(info, item)
			}
			continue
		}
		letters += "?"
		info = append(info, fmt.Sprintf("bit %d (not known to this version)", bit))
	}
	return letters, problems, info
}

func kernelTaint(e sysEnv) Check {
	if r, ok := e.linuxOnly(labelTaint, "Host"); ok {
		return r
	}
	b, err := e.read("proc/sys/kernel/tainted")
	if err != nil {
		return unreadable(labelTaint, "Host", err, "Cannot read the kernel taint state.")
	}
	v, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	if err != nil {
		return result(labelTaint, "Host", Unknown, "—", "Invalid kernel taint value.")
	}
	if v == 0 {
		return result(labelTaint, "Host", Pass, "not tainted", "The kernel reports no taint flags.")
	}
	letters, problems, info := decodeTaint(v)
	if len(problems) > 0 {
		detail := "Taint flags show a kernel fault since boot: " + strings.Join(problems, "; ") + "."
		if len(info) > 0 {
			detail += " Informational: " + strings.Join(info, "; ") + "."
		}
		r := result(labelTaint, "Host", Warn, letters, detail)
		r.NextStep = "Review the kernel log since boot (journalctl -k -b) for the oops, warning or lockup that set the flag; flags stay set until the next reboot."
		return r
	}
	return result(labelTaint, "Host", Pass, letters, "Informational taint flags only: "+strings.Join(info, "; ")+". They do not indicate a fault by themselves.")
}

// fileNr parses /proc/sys/fs/file-nr: allocated, unused and maximum handles.
// Allocation can pass the maximum, because the kernel lets privileged
// processes exceed fs.file-max.
func fileNr(in string) (used, max uint64, err error) {
	f := strings.Fields(in)
	if len(f) != 3 {
		return 0, 0, errors.New("invalid file-nr")
	}
	var v [3]uint64
	for i := range f {
		if v[i], err = strconv.ParseUint(f[i], 10, 64); err != nil {
			return 0, 0, err
		}
	}
	if v[1] > v[0] || v[2] == 0 {
		return 0, 0, errors.New("inconsistent file-nr")
	}
	return v[0] - v[1], v[2], nil
}

// cappedPercent is used/max as a percentage, at most 100: a table that is over
// its limit (after the limit was lowered, or by privileged allocation) is full.
func cappedPercent(used, max uint64) float64 {
	if used >= max {
		return 100
	}
	return 100 * float64(used) / float64(max)
}

func fileHandles(e sysEnv, c Config) Check {
	if r, ok := e.linuxOnly(labelFileHandles, "Host"); ok {
		return r
	}
	b, err := e.read("proc/sys/fs/file-nr")
	if err != nil {
		return unreadable(labelFileHandles, "Host", err, "Cannot read system file-handle counters.")
	}
	used, max, err := fileNr(string(b))
	if err != nil {
		return result(labelFileHandles, "Host", Unknown, "—", "Invalid file-handle counters.")
	}
	limit := strconv.FormatUint(max, 10)
	if max >= 1<<62 {
		limit = "an effectively unlimited fs.file-max"
	}
	r := utilization(labelFileHandles, "Host", cappedPercent(used, max), c, fmt.Sprintf("%d file handles in use system-wide, of %s.", used, limit))
	if r.Status == Warn || r.Status == Fail {
		r.NextStep = "Find processes holding many descriptors (count /proc/<pid>/fd entries) and check for leaks before raising fs.file-max."
	}
	return r
}

func conntrack(e sysEnv, c Config) Check {
	if r, ok := e.linuxOnly(labelConntrack, "Network"); ok {
		return r
	}
	cb, errC := e.read("proc/sys/net/netfilter/nf_conntrack_count")
	mb, errM := e.read("proc/sys/net/netfilter/nf_conntrack_max")
	if errors.Is(errC, fs.ErrNotExist) && errors.Is(errM, fs.ErrNotExist) {
		return result(labelConntrack, "Network", Pass, "not loaded", "Netfilter connection tracking is not active in this network namespace, so there is no table to fill.")
	}
	if errC != nil || errM != nil {
		return unreadable(labelConntrack, "Network", errors.Join(errC, errM), "Cannot read connection-tracking counters.")
	}
	count, err1 := strconv.ParseUint(strings.TrimSpace(string(cb)), 10, 64)
	max, err2 := strconv.ParseUint(strings.TrimSpace(string(mb)), 10, 64)
	if err1 != nil || err2 != nil || max == 0 {
		return result(labelConntrack, "Network", Unknown, "—", "Invalid connection-tracking counters.")
	}
	r := utilization(labelConntrack, "Network", cappedPercent(count, max), c, fmt.Sprintf("%d of %d connection-tracking entries in use. When the table is full, the kernel drops new connections.", count, max))
	if r.Status == Warn || r.Status == Fail {
		r.NextStep = "Review connection rates and conntrack timeouts (conntrack -S) and look for 'table full, dropping packet' in the kernel log before raising nf_conntrack_max."
	}
	return r
}
