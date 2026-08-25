//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

// Package filesystemprobe contains the narrowly scoped host filesystem probe
// used by the filesystem Organizer and its unconfigured development fallback.
package filesystemprobe

import "golang.org/x/sys/unix"

func DirectoryUsageBytes(dir string) (int64, bool) {
	var stat unix.Statfs_t
	if err := unix.Statfs(dir, &stat); err != nil {
		return 0, false
	}
	used := int64(stat.Blocks-stat.Bavail) * int64(stat.Bsize)
	return used, true
}
