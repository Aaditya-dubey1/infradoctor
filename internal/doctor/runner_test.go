package doctor

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

func TestWorkerBoundAndOrder(t *testing.T) {
	const workers = 3
	started := make(chan struct{}, 20)
	release := make(chan struct{})
	var active, maximum atomic.Int32
	jobs := make([]job, 20)
	for i := range jobs {
		name := fmt.Sprintf("check-%d", i)
		jobs[i] = job{name: name, category: "Test", run: func(context.Context) Check {
			n := active.Add(1)
			for {
				old := maximum.Load()
				if n <= old || maximum.CompareAndSwap(old, n) {
					break
				}
			}
			started <- struct{}{}
			<-release
			active.Add(-1)
			return result(name, "Test", Pass, "ok", "fixture")
		}}
	}
	done := make(chan []Check, 1)
	go func() { done <- runJobs(context.Background(), workers, time.Second, jobs) }()
	for i := 0; i < workers; i++ {
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			close(release)
			t.Fatal("workers did not start")
		}
	}
	if n := active.Load(); n != workers {
		t.Errorf("active=%d, want %d", n, workers)
	}
	close(release)
	var checks []Check
	select {
	case checks = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("workers did not finish")
	}
	if maximum.Load() > workers || len(checks) != len(jobs) {
		t.Fatalf("max=%d results=%d", maximum.Load(), len(checks))
	}
	for i, c := range checks {
		if c.Name != jobs[i].name || c.Status != Pass {
			t.Errorf("index %d: %+v", i, c)
		}
	}
}

func TestWorkerCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	jobs := []job{
		{name: "first", category: "Test", run: func(ctx context.Context) Check {
			close(started)
			<-ctx.Done()
			// A network check that observed the ending context reports FAIL;
			// the runner must not present that as an endpoint failure.
			return networkFailure("first", "Test", ctx, ctx.Err())
		}},
		{name: "queued", category: "Test", run: func(context.Context) Check { t.Error("canceled queued job ran"); return Check{} }},
	}
	done := make(chan []Check, 1)
	go func() { done <- runJobs(ctx, 1, time.Minute, jobs) }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("first check did not start")
	}
	cancel()
	select {
	case checks := <-done:
		for _, c := range checks {
			if c.Status != Unknown {
				t.Errorf("canceled result: %+v", c)
			}
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancellation did not finish")
	}
}

func TestPerCheckDeadline(t *testing.T) {
	jobs := []job{{name: "wait", category: "Test", run: func(ctx context.Context) Check { <-ctx.Done(); return canceled("wait", "Test", ctx.Err()) }}}
	checks := runJobs(context.Background(), 1, 10*time.Millisecond, jobs)
	if checks[0].Status != Unknown || checks[0].DurationMS < 1 {
		t.Fatalf("%+v", checks[0])
	}
}
