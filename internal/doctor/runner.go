package doctor

import (
	"context"
	"os"
	"sync"
	"time"
)

type job struct {
	name, category string
	run            func(context.Context) Check
}

// runSafely isolates a defective check: a panic becomes an UNKNOWN result for
// that check instead of terminating the whole report. The panic value is not
// recorded because it may contain private runtime data.
func runSafely(ctx context.Context, j job) (c Check) {
	defer func() {
		if recover() != nil {
			c = result(j.name, j.category, Unknown, "—", "Check stopped by an internal error; state was not established.")
			c.NextStep = "Report this InfraDoctor defect with the tool version; rerun the remaining checks as needed."
		}
	}()
	return j.run(ctx)
}

// runJobs preserves input order and records queued cancellation exactly once.
// A check that completed its observation keeps it even if the run is canceled
// meanwhile; only results caused by the ending context are replaced.
func runJobs(ctx context.Context, workers int, timeout time.Duration, jobs []job) []Check {
	checks := make([]Check, len(jobs))
	if workers > len(jobs) {
		workers = len(jobs)
	}
	q := make(chan int)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := range q {
				j := jobs[n]
				if ctx.Err() != nil {
					checks[n] = canceled(j.name, j.category, ctx.Err())
					continue
				}
				start := time.Now()
				child, cancel := context.WithTimeout(ctx, timeout)
				check := runSafely(child, j)
				cancel()
				if check.interrupted && ctx.Err() != nil {
					check = canceled(j.name, j.category, ctx.Err())
				}
				check.DurationMS = time.Since(start).Milliseconds()
				checks[n] = check
			}
		}()
	}
	for i := range jobs {
		q <- i
	}
	close(q)
	wg.Wait()
	return checks
}

func Collect(ctx context.Context, c Config) (Report, error) {
	if err := c.Validate(); err != nil {
		return Report{}, err
	}
	start := time.Now()
	host, err := os.Hostname()
	if err != nil {
		host = "unknown"
	}
	jobs := []job{
		{name: environmentLabel, category: "Host", run: func(context.Context) Check { return executionEnvironment() }},
		{name: "CPU utilization", category: "Host", run: func(ctx context.Context) Check { return cpu(ctx, c) }},
		{name: "Memory utilization", category: "Host", run: func(context.Context) Check { return memory(c) }},
		{name: "Load average", category: "Host", run: func(context.Context) Check { return load() }},
	}
	for _, m := range c.Mounts {
		p := newFSProbe(m)
		jobs = append(jobs,
			job{name: m, category: "Storage", run: func(ctx context.Context) Check { return disk(ctx, p, c) }},
			job{name: inodeLabel(m), category: "Storage", run: func(ctx context.Context) Check { return inodes(ctx, p, c) }},
		)
	}
	for _, e := range c.TCP {
		jobs = append(jobs, job{name: e.Name, category: "Network", run: func(ctx context.Context) Check { return tcp(ctx, e) }})
	}
	for _, e := range c.HTTP {
		jobs = append(jobs, job{name: e.Name, category: "HTTP", run: func(ctx context.Context) Check { return httpCheck(ctx, e, c.CertWarnDays) }})
	}
	for _, s := range c.Services {
		jobs = append(jobs, job{name: s, category: "Service", run: func(ctx context.Context) Check { return service(ctx, s) }})
	}
	if len(c.Containers) > 0 {
		gate := &dockerGate{parent: ctx, timeout: time.Duration(c.TimeoutSeconds) * time.Second, check: dockerDaemon}
		jobs = append(jobs, job{name: dockerDaemonLabel, category: "Container", run: func(ctx context.Context) Check { return gatedDaemon(ctx, gate) }})
		for _, s := range c.Containers {
			jobs = append(jobs, job{name: s, category: "Container", run: func(ctx context.Context) Check { return gatedContainer(ctx, gate, s, container) }})
		}
	}
	r := Report{Host: host, CapturedAt: start.UTC(), Checks: runJobs(ctx, c.Workers, time.Duration(c.TimeoutSeconds)*time.Second, jobs), DurationMS: time.Since(start).Milliseconds()}
	r.finalize()
	return r, nil
}
