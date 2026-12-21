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
	// Execution environment, CPU, memory, load, plus capacity and inodes for
	// the default mount.
	if len(r.Checks) != 6 {
		t.Fatalf("default check count: %d", len(r.Checks))
	}
	for _, c := range r.Checks {
		if c.Status == Unknown {
			t.Errorf("default Linux counters unavailable: %+v", c)
		}
		if c.NextStep == "" || c.Detail == "" {
			t.Errorf("missing interpretation: %+v", c)
		}
	}
	if r.DurationMS < 1 || r.CapturedAt.Location() != time.UTC {
		t.Fatalf("invalid metadata: %+v", r)
	}
}
