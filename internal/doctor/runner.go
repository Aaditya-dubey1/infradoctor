package doctor

import (
	"context"
	"errors"
	"os"
	"sync"
	"time"
)

type job struct {
	id, name, category string
	run                func(context.Context) Check
}

// runSafely isolates a defective check: a panic becomes an UNKNOWN result for
// that check instead of terminating the whole report. The panic value is not
// recorded because it may contain private runtime data.
func runSafely(ctx context.Context, j job) (c Check) {
	defer func() {
		if recover() != nil {
			c = internalError(j.name, j.category)
		}
	}()
	return j.run(ctx)
}

// errInternal marks an observation stopped by a recovered panic in a goroutine
// that a check started. Every goroutine a check starts recovers its own
// panics: the worker's recovery does not cover other goroutines.
var errInternal = errors.New("internal error")

func internalError(name, category string) Check {
	c := result(name, category, Unknown, "—", "Check stopped by an internal error; state was not established.")
	c.NextStep = "Report this InfraDoctor defect with the tool version; rerun the remaining checks as needed."
	c.Reason = reasonInternal
	return c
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
					checks[n].ID = j.id
					continue
				}
				start := time.Now()
				child, cancel := context.WithTimeout(ctx, timeout)
				check := runSafely(child, j)
				cancel()
				if check.interrupted && ctx.Err() != nil {
					check = canceled(j.name, j.category, ctx.Err())
				}
				check.ID = j.id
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
	return collect(ctx, c, liveEnv())
}

// plan lists the jobs of one collection in report order: built-in checks
// that are not disabled, interleaved by category with configured checks.
func plan(ctx context.Context, c Config, e sysEnv) []job {
	var jobs []job
	builtin := func(id string, run func(context.Context) Check) {
		if c.disabled(id) {
			return
		}
		t, _ := checkType(id)
		jobs = append(jobs, job{id: id, name: t.Label, category: t.Category, run: run})
	}
	configured := func(id, name string, run func(context.Context) Check) {
		t, _ := checkType(id)
		jobs = append(jobs, job{id: id, name: name, category: t.Category, run: run})
	}
	builtin(idEnvironment, func(context.Context) Check { return executionEnvironment() })
	// cpu, memory and load read /proc directly; outside Linux say so rather
	// than reporting an unreadable source.
	linux := func(id string, run func(context.Context) Check) func(context.Context) Check {
		return func(ctx context.Context) Check {
			t, _ := checkType(id)
			if r, ok := e.linuxOnly(t.Label, t.Category); ok {
				return r
			}
			return run(ctx)
		}
	}
	builtin(idCPU, linux(idCPU, func(ctx context.Context) Check { return cpu(ctx, c) }))
	builtin(idMemory, linux(idMemory, func(context.Context) Check { return memory(c) }))
	builtin(idSwap, func(context.Context) Check { return swap(e, c) })
	builtin(idLoad, linux(idLoad, func(context.Context) Check { return load() }))
	for _, id := range []string{idCPUPressure, idMemoryPressure, idIOPressure} {
		builtin(id, func(context.Context) Check { return pressure(e, id) })
	}
	builtin(idOOMKills, func(context.Context) Check { return oomKills(e) })
	builtin(idTimeSync, func(context.Context) Check { return timeSync(e) })
	builtin(idReboot, func(context.Context) Check { return rebootRequired(e) })
	builtin(idTaint, func(context.Context) Check { return kernelTaint(e) })
	builtin(idFileHandles, func(context.Context) Check { return fileHandles(e, c) })
	slots := make(chan struct{}, maxStatfs)
	for _, m := range c.Mounts {
		p := e.probe(m, slots)
		configured(idCapacity, m, func(ctx context.Context) Check { return disk(ctx, p, c) })
		configured(idInodes, inodeLabel(m), func(ctx context.Context) Check { return inodes(ctx, p, c) })
	}
	builtin(idLocalFS, func(ctx context.Context) Check { return localFilesystems(ctx, e, c, slots) })
	builtin(idReadOnly, func(context.Context) Check { return readOnlyMounts(e) })
	builtin(idRAID, func(context.Context) Check { return softwareRAID(e) })
	builtin(idConntrack, func(context.Context) Check { return conntrack(e, c) })
	for _, ep := range c.TCP {
		configured(idTCP, ep.Name, func(ctx context.Context) Check { return tcp(ctx, ep) })
	}
	for _, ep := range c.HTTP {
		configured(idHTTP, ep.Name, func(ctx context.Context) Check { return httpCheck(ctx, ep, c.CertWarnDays) })
	}
	builtin(idFailedUnits, func(ctx context.Context) Check { return failedUnits(ctx, e) })
	for _, s := range c.Services {
		configured(idUnit, s, func(ctx context.Context) Check { return service(ctx, s) })
	}
	// One Docker daemon check is shared by configured containers and the
	// inventory; its own result is reported only when containers are configured.
	gate := &dockerGate{parent: ctx, timeout: time.Duration(c.TimeoutSeconds) * time.Second, check: func(ctx context.Context) Check {
		return dockerDaemonWithRunner(ctx, liveDockerEnv(), e.run)
	}}
	if len(c.Containers) > 0 {
		configured(idDocker, dockerDaemonLabel, func(ctx context.Context) Check { return gatedDaemon(ctx, gate) })
		for _, s := range c.Containers {
			configured(idContainer, s, func(ctx context.Context) Check { return gatedContainer(ctx, gate, s, container) })
		}
	}
	builtin(idInventory, func(ctx context.Context) Check { return dockerInventory(ctx, gate, e.run, c.Containers) })
	return jobs
}

func collect(ctx context.Context, c Config, e sysEnv) (Report, error) {
	if err := c.Validate(); err != nil {
		return Report{}, err
	}
	start := time.Now()
	host, err := os.Hostname()
	if err != nil {
		host = "unknown"
	}
	checks := runJobs(ctx, c.Workers, time.Duration(c.TimeoutSeconds)*time.Second, plan(ctx, c, e))
	r := Report{Host: host, CapturedAt: start.UTC(), Checks: checks, DurationMS: time.Since(start).Milliseconds()}
	r.finalize()
	return r, nil
}
