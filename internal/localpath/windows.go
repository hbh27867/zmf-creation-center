//go:build windows

package localpath

import (
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var (
	kernel32        = syscall.NewLazyDLL("kernel32.dll")
	getDriveTypeW   = kernel32.NewProc("GetDriveTypeW")
	winDriveFixed   = 3
	winDriveRemote  = 4
	winDriveUnknown = 0
)

func validateAbsolute(p string) error {
	if isUNC(p) || isDevicePath(p) {
		return errNonLocal
	}
	vol := filepath.VolumeName(p)
	if vol == "" || vol == `\\` || isUNC(vol) {
		return errNonLocal
	}
	if len(vol) != 2 || vol[1] != ':' {
		return errNonLocal
	}
	root := strings.ToUpper(vol) + `\`
	rootPtr, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		return errNonLocal
	}
	kind, _, _ := getDriveTypeW.Call(uintptr(unsafe.Pointer(rootPtr)))
	if kind != uintptr(winDriveFixed) {
		return errNonLocal
	}
	return nil
}
