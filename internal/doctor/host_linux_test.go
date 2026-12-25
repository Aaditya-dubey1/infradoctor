//go:build linux

package doctor

import (
	"context"
	"testing"
	"time"
)

// This integration test makes no assumptions about the host's utilization.
func TestLinuxHostSmoke(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r, err := Collect(ctx, DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	// Every automatic check, plus capacity and inodes for the default mount.
	automatic := 0
	for _, ct := range CheckTypes() {
		if ct.Automatic {
			automatic++
		}
	}
	if len(r.Checks) != automatic+2 {
		t.Fatalf("default check count: %d, want %d", len(r.Checks), automatic+2)
	}
	// These sources can be legitimately absent: no /etc/fstab or systemd in a
	// container, no oom_kill counter before Linux 4.13, no pressure stall
	// information before 4.20 or when booted with psi=0, and a Docker daemon
	// this user cannot reach.
	mayBeUnknown := map[string]bool{idReadOnly: true, idFailedUnits: true, idOOMKills: true, idCPUPressure: true, idMemoryPressure: true, idIOPressure: true, idInventory: true}
	for _, c := range r.Checks {
		if c.Status == Unknown && !mayBeUnknown[c.ID] {
			t.Errorf("default Linux counters unavailable: %+v", c)
		}
		if (c.Status == Unknown) != (c.Reason != "") {
			t.Errorf("reason must be set exactly for UNKNOWN: %+v", c)
		}
		if c.ID == "" || c.NextStep == "" || c.Detail == "" {
			t.Errorf("missing ID or interpretation: %+v", c)
		}
	}
	if r.DurationMS < 1 || r.CapturedAt.Location() != time.UTC {
		t.Fatalf("invalid metadata: %+v", r)
	}
}
