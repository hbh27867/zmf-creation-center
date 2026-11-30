//go:build !windows

package localpath

import "path/filepath"

func validateAbsolute(p string) error {
	if isUNC(p) || isDevicePath(p) || filepath.VolumeName(p) != "" && !filepath.IsAbs(p) {
		return errNonLocal
	}
	return nil
}
