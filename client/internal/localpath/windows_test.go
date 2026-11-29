//go:build windows

package localpath

import (
	"errors"
	"testing"
)

func TestValidateRejectsNonFixedDrive(t *testing.T) {
	for letter := 'A'; letter <= 'Z'; letter++ {
		path := string(letter) + `:\plugin`
		if _, err := Validate(path); errors.Is(err, errNonLocal) {
			return
		}
	}
	t.Skip("no non-fixed drive letter is available on this machine")
}
