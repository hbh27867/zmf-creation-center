//go:build linux

package nightrun

import (
	"context"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func processStart(ctx context.Context, pid int) (time.Time, bool) {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return time.Time{}, false
	}
	text := string(raw)
	idx := strings.LastIndexByte(text, ')')
	if idx < 0 {
		return time.Time{}, false
	}
	fields := strings.Fields(text[idx+1:])
	if len(fields) < 20 {
		return time.Time{}, false
	}
	ticks, err := strconv.ParseInt(fields[19], 10, 64)
	if err != nil {
		return time.Time{}, false
	}
	var info syscall.Sysinfo_t
	if err := syscall.Sysinfo(&info); err != nil {
		return time.Time{}, false
	}
	boot := time.Now().Add(-time.Duration(info.Uptime) * time.Second)
	return boot.Add(time.Duration(ticks) * time.Second / time.Hz).UTC(), true
}

func currentProcessIdentity() (ProcessIdentity, bool) {
	created, ok := processStart(context.Background(), os.Getpid())
	return ProcessIdentity{PID: os.Getpid(), CreatedAt: created}, ok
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
	created, ok := processStart(ctx, pid)
	return ProcessIdentity{PID: pid, CreatedAt: created}, ok
}
