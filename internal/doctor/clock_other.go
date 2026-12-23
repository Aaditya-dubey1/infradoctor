//go:build !linux

package doctor

func readClock() (clockState, error) { return clockState{}, errClockUnsupported }
