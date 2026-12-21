package doctor

import (
	"math"
	"testing"
)

func TestHostCounterEdgeCases(t *testing.T) {
	for _, body := range []string{"cpu 1 2", "cpu0 1 2 3 4", "cpu 1 2 -1 4", "cpu 18446744073709551615 1 0 0"} {
		if _, _, err := cpuCounters(body); err == nil {
			t.Errorf("accepted CPU counters: %q", body)
		}
	}
	for _, v := range []struct{ a, i, z, j uint64 }{{10, 5, 10, 5}, {10, 5, 9, 5}, {10, 5, 20, 4}, {10, 5, 20, 16}} {
		if _, err := cpuPercent(v.a, v.i, v.z, v.j); err == nil {
			t.Errorf("accepted invalid delta: %+v", v)
		}
	}
	if p, err := cpuPercent(100, 50, 200, 125); err != nil || p != 25 {
		t.Fatalf("CPU delta: %v %v", p, err)
	}
	for _, body := range []string{"MemTotal: 100 kB\nMemAvailable: 1 MB", "MemTotal: 100 kB\nMemAvailable: 1 kB\nMemAvailable: 2 kB", "MemTotal: -1 kB\nMemAvailable: 0 kB"} {
		if _, err := memoryPercent(body); err == nil {
			t.Errorf("accepted memory: %q", body)
		}
	}
	for _, body := range []string{"NaN 1 1", "+Inf 1 1", "-1 1 1", "1 2"} {
		if _, err := loadValues(body); err == nil {
			t.Errorf("accepted load %q", body)
		}
	}
	if v, err := loadValues("0.1 0.2 0.3 1/20 123"); err != nil || v != "0.1 / 0.2 / 0.3" {
		t.Fatalf("load: %q %v", v, err)
	}
	for _, n := range []float64{math.NaN(), math.Inf(1), -1, 101} {
		if percentStatus(n, DefaultConfig()) != Unknown {
			t.Errorf("invalid percentage %v not UNKNOWN", n)
		}
	}
}

func TestFilesystemUsage(t *testing.T) {
	// 100 blocks, 20 free, 10 available: df uses 80/(80+10), not 90/100.
	p, err := filesystemPercent(100, 20, 10)
	if err != nil || math.Abs(p-88.8888889) > 0.00001 {
		t.Fatalf("reserved blocks: %v %v", p, err)
	}
	for _, v := range []struct{ b, f, a uint64 }{{0, 0, 0}, {100, 101, 1}, {100, 20, 21}, {100, 100, 0}} {
		if _, err := filesystemPercent(v.b, v.f, v.a); err == nil {
			t.Errorf("accepted counters: %+v", v)
		}
	}
	if p, err := filesystemPercent(100, 100, 100); err != nil || p != 0 {
		t.Fatalf("empty disk: %v %v", p, err)
	}
}
