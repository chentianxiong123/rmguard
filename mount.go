package main

// mount.go — 跨平台挂载/分区逻辑（平台无关）。
//
// 平台分工：
//   - mount_linux.go   : Linux 实现 readMounts（读 /proc/self/mountinfo）。
//   - mount_other.go   : 非 Linux 的 readMounts（macOS/Windows 待实现 statfs/卷 API；
//     现阶段降级为单卷假设，跨卷由 rename 的 EXDEV 兜底报错，绝不静默丢数据）。
//
// 要新增一个平台，只需实现 readMounts 返回 []mountInfo（挂载点+设备号），
// 其余逻辑（findMount/sameDevice/trashDirFor）全在这里共享。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// mountInfo 描述一个挂载点。
type mountInfo struct {
	mountPoint string // 挂载路径（已解转义）
	device     string // 设备标识："major:minor"（Linux）或平台自定义
	fsType     string
}

// fallbackMounts 返回"单卷假设"的挂载表：把所有路径视为同一设备。
// 用于尚未实现分区监测的平台（macOS/Windows），保证单卷可用；
// 跨卷时 os.Rename 会返回 EXDEV，由调用方清晰报错（不静默丢数据）。
func fallbackMounts() []mountInfo {
	return []mountInfo{{mountPoint: "/", device: "same", fsType: "unknown"}}
}

// getuidFn 是可注入的 os.Getuid（测试可模拟 Windows 的 -1）。
var getuidFn = os.Getuid

// currentUID 返回当前用户 id；Windows 上 os.Getuid 为 -1，回退 0。
func currentUID() int {
	if id := getuidFn(); id >= 0 {
		return id
	}
	return 0
}

// findMount 返回包含 path 的最长挂载点。
func findMount(mounts []mountInfo, path string) *mountInfo {
	path = filepath.Clean(path)
	best, bestLen := -1, -1
	for i := range mounts {
		mp := mounts[i].mountPoint
		matched := false
		if mp == "/" {
			// Unix 根/单卷降级: 匹配绝对路径; 也匹配 Windows 盘符路径(C:\...),
			// 保证 Windows 单卷降级时所有路径都能落到同一设备。
			matched = strings.HasPrefix(path, "/") || isDrivePath(path)
		} else {
			matched = path == mp || strings.HasPrefix(path, mp+"/")
		}
		if matched && len(mp) > bestLen {
			best, bestLen = i, len(mp)
		}
	}
	if best == -1 {
		return nil
	}
	return &mounts[best]
}

// isDrivePath 判断是否 Windows 盘符路径（如 C:\Users\... 或 C:/...）。
func isDrivePath(p string) bool {
	return len(p) >= 2 && p[1] == ':'
}

// sameDevice 判断两个路径是否在同一设备（同分区）。
func sameDevice(mounts []mountInfo, a, b string) bool {
	ma, mb := findMount(mounts, a), findMount(mounts, b)
	if ma == nil || mb == nil {
		return false
	}
	return ma.device == mb.device
}

// trashDirFor 返回某个路径的"同分区"回收目录。
// 根文件系统上的文件 → ~/.rmguard-trash/（home 通常同设备）；
// 非根挂载上的文件 → <挂载点>/.rmguard-trash-<uid>/。
func trashDirFor(mounts []mountInfo, path string) (string, error) {
	mnt := findMount(mounts, path)
	if mnt == nil {
		return "", fmt.Errorf("找不到 %s 的挂载点", path)
	}
	if mnt.mountPoint == "/" {
		home, err := os.UserHomeDir()
		if err == nil && sameDevice(mounts, path, home) {
			return filepath.Join(home, ".rmguard-trash"), nil
		}
		// home 在别的设备：用文件所在根设备上的回收目录（可能无写权限，由调用方报错）
		return fmt.Sprintf("/.rmguard-trash-%d", currentUID()), nil
	}
	return filepath.Join(mnt.mountPoint, fmt.Sprintf(".rmguard-trash-%d", currentUID())), nil
}

// readMountsFn 是可注入的 readMounts（测试可替换为合成挂载表）。
var readMountsFn = readMounts
