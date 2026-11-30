//go:build !windows && !linux

package nightrun

import (
	"context"
	"os"
	"syscall"
)

// Non-Linux Unix platforms without a portable process-start-time API fail
// closed. A live PID alone is not sufficient identity.
func currentProcessIdentity() (ProcessIdentity, bool) {
	return ProcessIdentity{PID: os.Getpid()}, false
}

func processIdentity(ctx context.Context, pid int) (ProcessIdentity, bool) {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return ProcessIdentity{}, false
	}
	defer proc.Release()
	if err := proc.Signal(syscall.Signal(0)); err != nil {
		return ProcessIdentity{}, false
	}
	return ProcessIdentity{PID: pid}, false
}
