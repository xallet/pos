package runtimeinstall

import (
	"path/filepath"

	"golang.org/x/sys/windows"
)

func nativePowerShellPath() (string, error) {
	directory, err := windows.GetSystemDirectory()
	if err != nil {
		return "", err
	}
	return filepath.Join(directory, "WindowsPowerShell", "v1.0", "powershell.exe"), nil
}
