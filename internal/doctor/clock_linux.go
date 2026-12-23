package doctor

import "syscall"

// readClock queries the kernel clock with adjtimex in read-only mode (modes 0),
// which needs no privilege. It is the same signal timedatectl reports as
// "System clock synchronized".
func readClock() (clockState, error) {
	const (
		staUnsync = 0x0040 // STA_UNSYNC: no time service has synchronized the clock
		timeError = 5      // TIME_ERROR: the clock is not synchronized
	)
	var t syscall.Timex
	state, err := syscall.Adjtimex(&t)
	if err != nil {
		return clockState{}, err
	}
	return clockState{synced: t.Status&staUnsync == 0 && state != timeError, estErrorUS: int64(t.Esterror)}, nil
}
