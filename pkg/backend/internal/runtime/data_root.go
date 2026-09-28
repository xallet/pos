package runtime

import (
	"os"
	"path/filepath"
	stdRuntime "runtime"
)

// DefaultDataRoot is the canonical per-user location for the Xallet runtime.
// XALLET_DATA_ROOT remains available for packaged, test, and managed installs.
func DefaultDataRoot() string {
	if root := os.Getenv("XALLET_DATA_ROOT"); root != "" {
		return root
	}
	if stdRuntime.GOOS == "windows" {
		if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
			return filepath.Join(localAppData, "Xallet")
		}
		if appData := os.Getenv("APPDATA"); appData != "" {
			return filepath.Join(appData, "Xallet")
		}
	}
	if home := os.Getenv("HOME"); home != "" {
		switch {
		case stdRuntime.GOOS == "darwin":
			return filepath.Join(home, "Library", "Application Support", "Xallet")
		case os.Getenv("XDG_STATE_HOME") != "":
			return filepath.Join(os.Getenv("XDG_STATE_HOME"), "xallet")
		default:
			return filepath.Join(home, ".local", "state", "xallet")
		}
	}
	return ".xallet"
}
