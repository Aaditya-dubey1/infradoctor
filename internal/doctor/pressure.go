package doctor

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"strconv"
	"strings"
	"syscall"
)

// Pressure stall information (PSI, Linux 4.20+) reports the share of recent
// time in which tasks were stalled waiting for a resource: "some" when at
// least one task waited, "full" when every non-idle task did. It shows
// contention that utilization percentages hide, such as a host at 60% memory
// use that is already reclaiming hard.
const (
	psiSomeWarn = 20.0 // share of the last minute with at least one task stalled
	psiFullWarn = 5.0  // share of the last minute with all non-idle tasks stalled
)

type psiLine struct{ avg10, avg60, avg300 float64 }

// parsePSI reads a /proc/pressure file. The "some" line is required; the
// "full" line is optional, because kernels before 5.13 omit it for CPU.
func parsePSI(in string) (some, full psiLine, hasFull bool, err error) {
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(in), "\n") {
		f := strings.Fields(line)
		if len(f) != 5 || (f[0] != "some" && f[0] != "full") || seen[f[0]] {
			return some, full, false, errors.New("invalid pressure line")
		}
		seen[f[0]] = true
		var avg [3]float64
		for i, key := range []string{"avg10=", "avg60=", "avg300="} {
			s, ok := strings.CutPrefix(f[i+1], key)
			n, perr := strconv.ParseFloat(s, 64)
			if !ok || perr != nil || math.IsNaN(n) || n < 0 || n > 100 {
				return some, full, false, errors.New("invalid pressure average")
			}
			avg[i] = n
		}
		v := psiLine{avg[0], avg[1], avg[2]}
		s, ok := strings.CutPrefix(f[4], "total=")
		if _, perr := strconv.ParseUint(s, 10, 64); !ok || perr != nil {
			return some, full, false, errors.New("invalid pressure total")
		}
		if f[0] == "some" {
			some = v
		} else {
			full, hasFull = v, true
		}
	}
	if !seen["some"] {
		return some, full, false, errors.New("missing pressure line")
	}
	return some, full, hasFull, nil
}

type pressureKind struct {
	id, label, file, resource, nextStep string
	judgeFull                           bool
}

var pressureKinds = map[string]pressureKind{
	idCPUPressure:    {idCPUPressure, labelCPUPressure, "proc/pressure/cpu", "CPU", "Compare with CPU utilization and load; find the busiest processes (top, pidstat 1) and check CPU limits or noisy neighbours before resizing.", false},
	idMemoryPressure: {idMemoryPressure, labelMemoryPressure, "proc/pressure/memory", "memory", "Check reclaim and swap activity (vmstat 1) and recent OOM kills; find the largest processes before changing memory limits.", true},
	idIOPressure:     {idIOPressure, labelIOPressure, "proc/pressure/io", "I/O", "Find the busy devices and processes (iostat -x 1, iotop) and check for a failing disk or a saturated volume before tuning.", true},
}

// psiUnsupported reports whether a read error means the kernel offers no PSI:
// an old kernel or one built without it (no file), or PSI disabled at boot
// with psi=0, which is the default on some distributions (EOPNOTSUPP).
func psiUnsupported(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.EOPNOTSUPP)
}

func pressure(e sysEnv, id string) Check {
	k := pressureKinds[id]
	if r, ok := e.linuxOnly(k.label, "Host"); ok {
		return r
	}
	b, err := e.read(k.file)
	if psiUnsupported(err) {
		r := result(k.label, "Host", Unknown, "—", "This kernel does not report pressure stall information.")
		r.Reason = reasonUnsupported
		r.NextStep = "PSI needs Linux 4.20 or newer built with CONFIG_PSI; on some distributions (such as RHEL 8) add psi=1 to the kernel command line. Until then, rely on utilization and load."
		return r
	}
	if err != nil {
		return unreadable(k.label, "Host", err, "Cannot read pressure stall information.")
	}
	some, full, hasFull, err := parsePSI(string(b))
	if err != nil {
		return result(k.label, "Host", Unknown, "—", "Invalid pressure stall information.")
	}
	// Judge the one-decimal values that are displayed.
	s60 := math.Round(some.avg60*10) / 10
	f60 := math.Round(full.avg60*10) / 10
	judgeFull := k.judgeFull && hasFull
	value := fmt.Sprintf("some %.1f%%", s60)
	detail := fmt.Sprintf("Share of the last minute in which some tasks were stalled waiting for %s. Over 10 s / 5 min: %.1f%% / %.1f%%.", k.resource, some.avg10, some.avg300)
	threshold := fmt.Sprintf("WARN when some >= %g%% of the last minute", psiSomeWarn)
	if judgeFull {
		value += fmt.Sprintf(" · full %.1f%%", f60)
		detail = fmt.Sprintf("Share of the last minute in which some tasks, or all non-idle tasks (full), were stalled waiting for %s. Over 10 s / 5 min: some %.1f%% / %.1f%%, full %.1f%% / %.1f%%.", k.resource, some.avg10, some.avg300, full.avg10, full.avg300)
		threshold += fmt.Sprintf(" or full >= %g%%", psiFullWarn)
	}
	status := Pass
	if s60 >= psiSomeWarn || (judgeFull && f60 >= psiFullWarn) {
		status = Warn
	}
	r := result(k.label, "Host", status, value, detail)
	r.Threshold = threshold + "; pressure never FAILs on its own"
	if status == Warn {
		r.NextStep = k.nextStep
	}
	return r
}
