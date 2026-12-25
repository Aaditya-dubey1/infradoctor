package doctor

import (
	"errors"
	"io/fs"
	"os"
	"runtime"
)

// sysEnv is the view of the system that automatic checks read: files below a
// root directory, the operating system, a command runner and the kernel clock.
// Checks never touch the live system directly, so tests supply fixtures and a
// later release can point the root at a mounted host filesystem.
type sysEnv struct {
	fs     fs.FS // the system root; paths are relative, such as "proc/meminfo"
	goos   string
	run    commandRunner
	clock  func() (clockState, error)
	statfs func(mount string) (fsStats, error) // nil means the live statfs
}

func liveEnv() sysEnv {
	return sysEnv{fs: os.DirFS("/"), goos: runtime.GOOS, run: runCommand, clock: readClock, statfs: statFS}
}

// probe returns a statfs probe for a mount that shares the collection's slots.
func (e sysEnv) probe(mount string, slots chan struct{}) *fsProbe {
	stat := e.statfs
	if stat == nil {
		stat = statFS
	}
	return &fsProbe{mount: mount, stat: stat, slots: slots}
}

func (e sysEnv) read(name string) ([]byte, error) { return fs.ReadFile(e.fs, name) }

// exists reports whether a path is present; any other error is returned so a
// permission problem is never mistaken for absence.
func (e sysEnv) exists(name string) (bool, error) {
	_, err := fs.Stat(e.fs, name)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return false, err
}

// linuxOnly returns UNKNOWN for a check that reads Linux kernel interfaces when
// running elsewhere, so a missing /proc is never read as "nothing found".
func (e sysEnv) linuxOnly(name, category string) (Check, bool) {
	if e.goos == "linux" {
		return Check{}, false
	}
	r := result(name, category, Unknown, "—", "This check reads Linux kernel interfaces and requires Linux.")
	r.Reason = reasonUnsupported
	return r, true
}

// unreadable is the UNKNOWN result for a source that could not be read. A
// permission error is reported as such, because it is a different gap from a
// missing or broken source: more access, not a fix, would close it.
func unreadable(name, category string, err error, detail string) Check {
	r := result(name, category, Unknown, "—", detail)
	if errors.Is(err, fs.ErrPermission) {
		r.Detail += " Permission was denied."
		r.Reason = reasonAccess
	}
	return r
}

// clockState is the kernel's view of time synchronization (adjtimex).
type clockState struct {
	synced     bool
	estErrorUS int64
}

var errClockUnsupported = errors.New("kernel clock status requires Linux")

// maxItems bounds discovered names kept in a result.
const maxItems = 20

func capItems(items []string) []string {
	if len(items) > maxItems {
		return items[:maxItems]
	}
	return items
}
