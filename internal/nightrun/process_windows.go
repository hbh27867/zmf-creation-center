//go:build windows

package nightrun

import (
	"context"
	"os"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var procProcessTimes = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetProcessTimes")

func currentProcessIdentity() (ProcessIdentity, bool) {
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(os.Getpid()))
	if err != nil {
		return ProcessIdentity{}, false
	}
	defer windows.CloseHandle(handle)
	var created, exited, kernel, user syscall.Filetime
	if ok, _, _ := procProcessTimes.Call(uintptr(handle), uintptr(unsafe.Pointer(&created)), uintptr(unsafe.Pointer(&exited)), uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user))); ok == 0 {
		return ProcessIdentity{}, false
	}
	return ProcessIdentity{PID: os.Getpid(), CreatedAt: time.Unix(0, created.Nanoseconds()).UTC()}, true
}

func processIdentity(ctx context.Context, pid int) (ProcessIdentity, bool) {
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return ProcessIdentity{}, false
	}
	defer windows.CloseHandle(handle)
	var exitCode uint32
	if err := windows.GetExitCodeProcess(handle, &exitCode); err != nil || exitCode != 259 {
		return ProcessIdentity{}, false
	}
	var created, exited, kernel, user syscall.Filetime
	if ok, _, _ := procProcessTimes.Call(uintptr(handle), uintptr(unsafe.Pointer(&created)), uintptr(unsafe.Pointer(&exited)), uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user))); ok == 0 {
		return ProcessIdentity{}, false
	}
	return ProcessIdentity{PID: pid, CreatedAt: time.Unix(0, created.Nanoseconds()).UTC()}, true
}
