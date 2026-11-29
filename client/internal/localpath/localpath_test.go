package localpath

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestValidateRejectsNetworkAndDevicePathsBeforeAccess(t *testing.T) {
	for _, raw := range []string{
		`\\attacker.example\share\plugin`,
		`//attacker.example/share/plugin`,
		`\\?\C:\plugin`,
		`\\.\pipe\handraw`,
		`\Device\HarddiskVolume1\plugin`,
		`https://attacker.example/plugin.zip`,
	} {
		t.Run(raw, func(t *testing.T) {
			if _, err := Validate(raw); !errors.Is(err, errNonLocal) {
				t.Fatalf("Validate(%q) error = %v, want non-local rejection", raw, err)
			}
		})
	}
}

func TestValidateAllowsLocalPathAndResolvesSymlink(t *testing.T) {
	root := t.TempDir()
	realDir := filepath.Join(root, "real")
	if err := os.Mkdir(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(realDir, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	got, err := Validate(filepath.Join(link, "not-created", "plugin"))
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(realDir, "not-created", "plugin")
	if got != want {
		t.Fatalf("Validate resolved path = %q, want %q", got, want)
	}
}
