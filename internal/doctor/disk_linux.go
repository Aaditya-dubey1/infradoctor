//go:build linux

package doctor

import (
	"syscall"
)

func statFS(mount string) (fsStats, error) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(mount, &s); err != nil {
		return fsStats{}, err
	}
	return fsStats{Blocks: uint64(s.Blocks), Bfree: uint64(s.Bfree), Bavail: uint64(s.Bavail), Files: uint64(s.Files), Ffree: uint64(s.Ffree)}, nil
}
