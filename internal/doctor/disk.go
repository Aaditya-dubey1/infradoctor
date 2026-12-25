package doctor

import (
	"context"
	"errors"
	"sync"
)

// fsStats holds the statfs counters the storage checks use.
type fsStats struct{ Blocks, Bfree, Bavail, Files, Ffree uint64 }

var errFSUnsupported = errors.New("local filesystem checks require Linux")

// fsProbe performs one statfs call per mount, shared by its capacity and inode
// checks. statfs on a stalled network mount (NFS/CIFS) can block in the kernel
// and ignores cancellation, so the call runs in its own goroutine and each
// check waits only until its deadline. A blocked call is abandoned, not
// retried, so a stalled mount costs at most one stuck goroutine.
//
// A call blocked in the kernel also holds an OS thread, so the probes of one
// collection share slots: at most maxStatfs calls are in flight, and a stuck
// call keeps its slot. Probes beyond that wait for a slot and report the
// deadline like a stalled call, so stalled mounts can never pile up threads.
type fsProbe struct {
	mount string
	stat  func(string) (fsStats, error)
	slots chan struct{} // nil means unbounded
	once  sync.Once
	done  chan struct{}
	st    fsStats
	err   error
}

// maxStatfs bounds the statfs calls in flight during one collection.
const maxStatfs = 2

// start begins the statfs call, at most once, without waiting for it.
func (p *fsProbe) start() {
	p.once.Do(func() {
		p.done = make(chan struct{})
		go func() {
			defer close(p.done)
			defer func() {
				if recover() != nil {
					p.st, p.err = fsStats{}, errInternal
				}
			}()
			if p.slots != nil {
				p.slots <- struct{}{}
				defer func() { <-p.slots }()
			}
			p.st, p.err = p.stat(p.mount)
		}()
	})
}

// wait returns the statfs result, or the context's error if it ends first.
func (p *fsProbe) wait(ctx context.Context) (fsStats, error) {
	p.start()
	select {
	case <-p.done:
		return p.st, p.err
	case <-ctx.Done():
		return fsStats{}, ctx.Err()
	}
}

// fsUnavailable explains why a storage observation was not made.
func fsUnavailable(ctx context.Context, name string, err error) Check {
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		r := result(name, "Storage", Unknown, "—", stalledFSDetail)
		r.NextStep = stalledFSNextStep
		r.Reason = reasonTimeout
		r.interrupted = true
		return r
	case ctx.Err() != nil:
		return canceled(name, "Storage", ctx.Err())
	case errors.Is(err, errInternal):
		return internalError(name, "Storage")
	case errors.Is(err, errFSUnsupported):
		r := result(name, "Storage", Unknown, "—", "Local filesystem checks require Linux.")
		r.Reason = reasonUnsupported
		return r
	default:
		return unreadable(name, "Storage", err, unknownFSDetail)
	}
}

func disk(ctx context.Context, p *fsProbe, c Config) Check {
	s, err := p.wait(ctx)
	if err != nil {
		return fsUnavailable(ctx, p.mount, err)
	}
	pct, err := filesystemPercent(s.Blocks, s.Bfree, s.Bavail)
	if err != nil {
		return result(p.mount, "Storage", Unknown, "—", "Filesystem counters are invalid or no usable capacity is available.")
	}
	return utilization(p.mount, "Storage", pct, c, capacityDetail)
}

func inodes(ctx context.Context, p *fsProbe, c Config) Check {
	s, err := p.wait(ctx)
	if err != nil {
		return fsUnavailable(ctx, inodeLabel(p.mount), err)
	}
	return inodeCheck(p.mount, s.Files, s.Ffree, c)
}

// filesystemPercent matches df's unrounded Use%: used / (used + available).
// Free blocks reserved for privileged users are excluded from the denominator.
func filesystemPercent(blocks, free, available uint64) (float64, error) {
	if blocks == 0 || free > blocks || available > free {
		return 0, errors.New("invalid filesystem counters")
	}
	used := blocks - free
	if used+available == 0 {
		return 0, errors.New("no usable filesystem capacity")
	}
	return 100 * float64(used) / float64(used+available), nil
}

// errNoInodeLimit marks filesystems such as btrfs that allocate inodes
// dynamically and report a total of zero.
var errNoInodeLimit = errors.New("filesystem reports no fixed inode limit")

// inodePercent matches df -i's IUse%: (total - free) / total.
func inodePercent(files, free uint64) (float64, error) {
	if files == 0 {
		return 0, errNoInodeLimit
	}
	if free > files {
		return 0, errors.New("invalid inode counters")
	}
	return 100 * float64(files-free) / float64(files), nil
}

// inodeLabel names the inode check for a mount. It cannot collide with a
// mount label, which must be an absolute path.
func inodeLabel(mount string) string { return "Inodes " + mount }

const (
	capacityDetail  = "Used / (used + available) capacity; reserved blocks excluded from denominator. df rounds up; this report shows one decimal."
	inodeDetail     = "Used inodes / total inodes, as df -i reports. Exhaustion blocks new files even when capacity remains."
	noInodeDetail   = "Filesystem allocates inodes dynamically (for example btrfs); no fixed inode limit applies."
	inodeNextStep   = "Review inode usage with df -i and find directories holding many small files; do not delete data without review."
	unknownFSDetail = "Filesystem statistics unavailable."

	stalledFSDetail   = "Filesystem did not respond within the per-check deadline; a network mount (NFS/CIFS) may be stalled. State was not established."
	stalledFSNextStep = "Check the mount's server and network path (for example mount, dmesg and the storage server) before relying on this host's storage; do not force-unmount without review."
)

func inodeCheck(mount string, files, free uint64, c Config) Check {
	name := inodeLabel(mount)
	p, err := inodePercent(files, free)
	if errors.Is(err, errNoInodeLimit) {
		return result(name, "Storage", Pass, "n/a", noInodeDetail)
	}
	if err != nil {
		return result(name, "Storage", Unknown, "—", "Inode counters are invalid.")
	}
	r := utilization(name, "Storage", p, c, inodeDetail)
	if r.Status != Pass {
		r.NextStep = inodeNextStep
	}
	return r
}
