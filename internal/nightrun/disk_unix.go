//go:build !windows

package nightrun

import "syscall"

func diskFreeBytes(path string) (int64, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return 0, err
	}
	return stat.Bavail * int64(stat.Bsize), nil
}
