//go:build linux

package main

// mount_linux.go — Linux 分区监测：/proc/self/mountinfo。
// 解析挂载点 + 设备号(major:minor)，用于同分区判断与回收站定位。

import (
	"os"
	"strings"
)

// mountInfoPath 是可注入的 mountinfo 路径（测试可模拟读/解析错误）。
var mountInfoPath = "/proc/self/mountinfo"

// readMounts 解析 /proc/self/mountinfo。
func readMounts() ([]mountInfo, error) {
	data, err := os.ReadFile(mountInfoPath)
	if err != nil {
		return nil, err
	}
	var mounts []mountInfo
	for _, line := range strings.Split(string(data), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, " - ", 2)
		left := strings.Fields(parts[0])
		if len(left) < 5 {
			continue
		}
		mi := mountInfo{
			mountPoint: unescapeMount(left[4]),
			device:     left[2],
		}
		if len(parts) == 2 {
			right := strings.Fields(parts[1])
			if len(right) > 0 {
				mi.fsType = right[0]
			}
		}
		mounts = append(mounts, mi)
	}
	return mounts, nil
}

// unescapeMount 还原 mountinfo 里的转义。
func unescapeMount(s string) string {
	r := strings.NewReplacer("\\040", " ", "\\011", "\t", "\\012", "\n", "\\134", "\\")
	return r.Replace(s)
}
