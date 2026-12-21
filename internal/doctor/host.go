package doctor

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"
)

func percentStatus(n float64, c Config) Status {
	if math.IsNaN(n) || math.IsInf(n, 0) || n < 0 || n > 100 {
		return Unknown
	}
	if n >= c.FailPercent {
		return Fail
	}
	if n >= c.WarnPercent {
		return Warn
	}
	return Pass
}

// utilization judges the same one-decimal value it displays, so a reading
// shown as "80.0%" is never PASS against an 80% warning threshold.
func utilization(name, category string, p float64, c Config, detail string) Check {
	shown := math.Round(p*10) / 10
	status := percentStatus(shown, c)
	r := result(name, category, status, fmt.Sprintf("%.1f%%", shown), detail)
	r.Threshold = fmt.Sprintf("WARN >= %g%%; FAIL >= %g%%", c.WarnPercent, c.FailPercent)
	if status != Unknown {
		r.Measure = &Measure{Value: shown, Unit: "%", WarnAt: c.WarnPercent, FailAt: c.FailPercent}
	}
	return r
}

func memoryPercent(in string) (float64, error) {
	var total, available uint64
	seen := map[string]bool{}
	sc := bufio.NewScanner(strings.NewReader(in))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 0 || (f[0] != "MemTotal:" && f[0] != "MemAvailable:") {
			continue
		}
		if len(f) != 3 || f[2] != "kB" || seen[f[0]] {
			return 0, errors.New("invalid memory counter format")
		}
		seen[f[0]] = true
		v, err := strconv.ParseUint(f[1], 10, 64)
		if err != nil {
			return 0, err
		}
		if f[0] == "MemTotal:" {
			total = v
		} else {
			available = v
		}
	}
	if err := sc.Err(); err != nil {
		return 0, err
	}
	if total == 0 || !seen["MemAvailable:"] || available > total {
		return 0, errors.New("invalid memory counters")
	}
	return 100 * float64(total-available) / float64(total), nil
}

func memory(c Config) Check {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return result("Memory utilization", "Host", Unknown, "—", "Cannot read Linux memory counters.")
	}
	p, err := memoryPercent(string(b))
	if err != nil {
		return result("Memory utilization", "Host", Unknown, "—", "Memory counters unavailable or invalid.")
	}
	return utilization("Memory utilization", "Host", p, c, "Used memory based on MemAvailable, including reclaimable memory as available.")
}

func cpuCounters(in string) (total, idle uint64, err error) {
	f := strings.Fields(strings.SplitN(in, "\n", 2)[0])
	if len(f) < 5 || f[0] != "cpu" {
		return 0, 0, errors.New("invalid CPU counters")
	}
	// guest and guest_nice are already included in user/nice; iowait counts as idle.
	if len(f) > 9 {
		f = f[:9]
	}
	for i, s := range f[1:] {
		v, e := strconv.ParseUint(s, 10, 64)
		if e != nil || ^uint64(0)-total < v {
			return 0, 0, errors.New("invalid or overflowing CPU counters")
		}
		total += v
		if i == 3 || i == 4 {
			idle += v
		}
	}
	return
}

func cpuPercent(a, i, z, j uint64) (float64, error) {
	if z <= a || j < i || j-i > z-a {
		return 0, errors.New("CPU counters reset or invalid")
	}
	return 100 * (1 - float64(j-i)/float64(z-a)), nil
}

func cpu(ctx context.Context, c Config) Check {
	name := "CPU utilization"
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return result(name, "Host", Unknown, "—", "Cannot read Linux CPU counters.")
	}
	a, i, err := cpuCounters(string(b))
	if err != nil {
		return result(name, "Host", Unknown, "—", "Invalid CPU counters.")
	}
	t := time.NewTimer(250 * time.Millisecond)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return canceled(name, "Host", ctx.Err())
	case <-t.C:
	}
	b, err = os.ReadFile("/proc/stat")
	if err != nil {
		return result(name, "Host", Unknown, "—", "Cannot read second CPU sample.")
	}
	z, j, err := cpuCounters(string(b))
	if err != nil {
		return result(name, "Host", Unknown, "—", "Invalid CPU counters.")
	}
	p, err := cpuPercent(a, i, z, j)
	if err != nil {
		return result(name, "Host", Unknown, "—", "CPU counters reset or invalid.")
	}
	return utilization(name, "Host", p, c, "250 ms CPU sample; iowait is idle, guest time is not counted twice. Not a long-term average.")
}

func loadValues(in string) (string, error) {
	f := strings.Fields(in)
	if len(f) < 3 {
		return "", errors.New("missing load values")
	}
	for _, s := range f[:3] {
		n, err := strconv.ParseFloat(s, 64)
		if err != nil || n < 0 || math.IsNaN(n) || math.IsInf(n, 0) {
			return "", errors.New("invalid load value")
		}
	}
	return strings.Join(f[:3], " / "), nil
}

func load() Check {
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return result("Load average", "Host", Unknown, "—", "Linux load average unavailable.")
	}
	v, err := loadValues(string(b))
	if err != nil {
		return result("Load average", "Host", Unknown, "—", "Invalid load average.")
	}
	return result("Load average", "Host", Pass, v, fmt.Sprintf("1 / 5 / 15 min load; %d logical CPUs. PASS means counters were read; no load threshold is applied.", runtime.NumCPU()))
}
