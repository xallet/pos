package runtime

import (
	"os"
	"testing"
)

func TestParseMemoryCapacityBytes(t *testing.T) {
	for _, test := range []struct {
		name       string
		value      string
		multiplier uint64
		want       uint64
	}{
		{name: "darwin bytes", value: "17179869184\n", multiplier: 1, want: 16 * 1024 * 1024 * 1024},
		{name: "linux kibibytes", value: "16384", multiplier: 1024, want: 16 * 1024 * 1024},
		{name: "invalid", value: "unknown", multiplier: 1},
		{name: "overflow", value: "18446744073709551615", multiplier: 2},
		{name: "zero multiplier", value: "16", multiplier: 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := parseMemoryCapacityBytes(test.value, test.multiplier); got != test.want {
				t.Fatalf("parseMemoryCapacityBytes(%q, %d) = %d, want %d", test.value, test.multiplier, got, test.want)
			}
		})
	}
}

func TestLinuxMemoryCapacityUsesEffectiveCgroupLimit(t *testing.T) {
	const gib = uint64(1024 * 1024 * 1024)
	for _, test := range []struct {
		name  string
		files map[string]string
		want  uint64
	}{
		{name: "v2 limited", files: map[string]string{"/proc/meminfo": "MemTotal:       16777216 kB\n", "/sys/fs/cgroup/memory.max": "2147483648\n"}, want: 2 * gib},
		{name: "v2 unlimited", files: map[string]string{"/proc/meminfo": "MemTotal:       16777216 kB\n", "/sys/fs/cgroup/memory.max": "max\n"}, want: 16 * gib},
		{name: "v1 limited", files: map[string]string{"/proc/meminfo": "MemTotal:       16777216 kB\n", "/sys/fs/cgroup/memory/memory.limit_in_bytes": "4294967296\n"}, want: 4 * gib},
		{name: "cgroup above host", files: map[string]string{"/proc/meminfo": "MemTotal:       16777216 kB\n", "/sys/fs/cgroup/memory.max": "9223372036854771712\n"}, want: 16 * gib},
	} {
		t.Run(test.name, func(t *testing.T) {
			readFile := func(path string) ([]byte, error) {
				value, found := test.files[path]
				if !found {
					return nil, os.ErrNotExist
				}
				return []byte(value), nil
			}
			if got := linuxMemoryCapacityBytes(readFile); got != test.want {
				t.Fatalf("linuxMemoryCapacityBytes() = %d, want %d", got, test.want)
			}
		})
	}
}

func TestLinuxCPUCapacityUsesEffectiveCgroupQuota(t *testing.T) {
	for _, test := range []struct {
		name  string
		files map[string]string
		want  float64
	}{
		{name: "v2 quota", files: map[string]string{"/sys/fs/cgroup/cpu.max": "150000 100000\n"}, want: 1.5},
		{name: "v2 unlimited", files: map[string]string{"/sys/fs/cgroup/cpu.max": "max 100000\n"}, want: 8},
		{name: "v1 quota", files: map[string]string{"/sys/fs/cgroup/cpu/cpu.cfs_quota_us": "200000\n", "/sys/fs/cgroup/cpu/cpu.cfs_period_us": "100000\n"}, want: 2},
		{name: "quota above host", files: map[string]string{"/sys/fs/cgroup/cpu.max": "1600000 100000\n"}, want: 8},
	} {
		t.Run(test.name, func(t *testing.T) {
			readFile := func(path string) ([]byte, error) {
				value, found := test.files[path]
				if !found {
					return nil, os.ErrNotExist
				}
				return []byte(value), nil
			}
			if got := linuxCPUCapacity(readFile, 8); got != test.want {
				t.Fatalf("linuxCPUCapacity() = %v, want %v", got, test.want)
			}
		})
	}
}
