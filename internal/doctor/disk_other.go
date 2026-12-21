//go:build !linux

package doctor

func statFS(string) (fsStats, error) { return fsStats{}, errFSUnsupported }
