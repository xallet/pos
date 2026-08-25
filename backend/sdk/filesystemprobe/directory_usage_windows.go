//go:build windows

package filesystemprobe

import "golang.org/x/sys/windows"

func DirectoryUsageBytes(dir string) (int64, bool) {
	var available, total, free uint64
	if err := windows.GetDiskFreeSpaceEx(windows.StringToUTF16Ptr(dir), &available, &total, &free); err != nil {
		return 0, false
	}
	if free > total {
		return 0, false
	}
	return int64(total - free), true
}
