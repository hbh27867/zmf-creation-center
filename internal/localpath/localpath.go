// Package localpath rejects network and device paths before filesystem access.
package localpath

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var errNonLocal = errors.New("仅允许本机固定磁盘上的路径，不支持 UNC、网络驱动器或设备路径")

// Validate returns a clean absolute path after checking both the supplied path
// and its resolved local symlink target. It does not require the path to exist.
func Validate(raw string) (string, error) {
	p := strings.TrimSpace(strings.Trim(raw, `"'`))
	if p == "" {
		return "", errors.New("本地路径不能为空")
	}
	if strings.Contains(p, "://") || isUNC(p) || isDevicePath(p) {
		return "", errNonLocal
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("无效的本地路径：%w", err)
	}
	abs = filepath.Clean(abs)
	if err := validateAbsolute(abs); err != nil {
		return "", err
	}

	// Resolve the nearest existing ancestor so a not-yet-created path is also
	// checked, then re-check the fully resolved target before any caller stats it.
	check := abs
	var missing []string
	for {
		resolved, evalErr := filepath.EvalSymlinks(check)
		if evalErr == nil {
			if err := validateAbsolute(resolved); err != nil {
				return "", err
			}
			for i := len(missing) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, missing[i])
			}
			abs = filepath.Clean(resolved)
			break
		}
		if !os.IsNotExist(evalErr) {
			return "", fmt.Errorf("无法解析本地路径：%w", evalErr)
		}
		parent := filepath.Dir(check)
		if parent == check {
			break
		}
		missing = append(missing, filepath.Base(check))
		check = parent
	}
	if err := validateAbsolute(abs); err != nil {
		return "", err
	}
	return abs, nil
}

func isUNC(p string) bool {
	return strings.HasPrefix(p, `\\`) || strings.HasPrefix(p, "//")
}

func isDevicePath(p string) bool {
	lower := strings.ToLower(strings.ReplaceAll(p, "/", `\`))
	return strings.HasPrefix(lower, `\\.\`) || strings.HasPrefix(lower, `\??\`) ||
		strings.HasPrefix(lower, `\device\`)
}
