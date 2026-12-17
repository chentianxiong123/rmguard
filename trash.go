package main

// trash.go — 分区监测 + 同分区回收站（原地 mv = rename）
//
// 核心原则（用户强调）：
//   - 不是"真回收站"，是自定义同分区回收目录。
//   - 同分区 = os.Rename = 原子、零拷贝、瞬间。
//   - 默认拒绝跨分区；--cross 可选允许（拷贝+删）。
//   - 分区监测：解析 /proc/self/mountinfo 拿挂载点 + 设备号(major:minor)。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// mountInfo 描述一个挂载点。
type mountInfo struct {
	mountPoint string // 挂载路径（已解转义）
	device     string // "major:minor"
	fsType     string
}

// readMounts 解析 /proc/self/mountinfo。
func readMounts() ([]mountInfo, error) {
	data, err := os.ReadFile("/proc/self/mountinfo")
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

// unescapeMount 还原 mountinfo 里的转义 (\040 空格, \011 tab, \012 换行, \134 反斜杠)。
func unescapeMount(s string) string {
	r := strings.NewReplacer("\\040", " ", "\\011", "\t", "\\012", "\n", "\\134", "\\")
	return r.Replace(s)
}

// findMount 返回包含 path 的最长挂载点。
func findMount(mounts []mountInfo, path string) *mountInfo {
	path = filepath.Clean(path)
	best, bestLen := -1, -1
	for i := range mounts {
		mp := mounts[i].mountPoint
		matched := false
		if mp == "/" {
			matched = strings.HasPrefix(path, "/")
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
		return fmt.Sprintf("/.rmguard-trash-%d", os.Getuid()), nil
	}
	return filepath.Join(mnt.mountPoint, fmt.Sprintf(".rmguard-trash-%d", os.Getuid())), nil
}

// put 把 path 移进回收站。mode:
//   - "per-partition"（默认）: 回收站建在文件所在分区（同分区 rename 原子）
//   - "unified"（统一）: 用 trashDir 作为唯一回收站；文件跨分区时默认拒绝(--cross 可选)
// allowCross=true 时跨分区退化为拷贝+删。
func put(path string, allowCross bool, mode, trashDir string) error {
	mounts, err := readMounts()
	if err != nil {
		return err
	}
	if _, err := os.Lstat(path); err != nil {
		return err
	}
	if mode == "unified" {
		if trashDir == "" {
			home, _ := os.UserHomeDir()
			trashDir = filepath.Join(home, ".rmguard-trash")
		}
	} else {
		// per-partition: 文件所在分区本地建回收站
		trashDir, err = trashDirFor(mounts, path)
		if err != nil {
			return err
		}
	}
	if err := os.MkdirAll(trashDir, 0o700); err != nil {
		return fmt.Errorf("创建回收目录失败 %s: %w", trashDir, err)
	}
	// 目标名（重名加时间戳，不覆盖）
	base := filepath.Base(path)
	dest := filepath.Join(trashDir, base)
	if _, err := os.Lstat(dest); err == nil {
		dest = filepath.Join(trashDir, base+"."+time.Now().Format("20060102T150405"))
	}

	if sameDevice(mounts, path, trashDir) {
		// 同分区：rename 原子
		if err := os.Rename(path, dest); err != nil {
			return fmt.Errorf("rename 失败: %w", err)
		}
	} else {
		if !allowCross {
			return fmt.Errorf("跨分区删除被拒绝（默认）: %s -> %s\n  同分区才允许；确需跨分区请用 --cross（退化为拷贝+删）",
				path, trashDir)
		}
		if err := copyDelete(path, dest); err != nil {
			return err
		}
	}
	// 边车记录（供 restore/list/purge）
	return recordMove(path, dest)
}

// copyDelete 跨分区兜底：拷贝到目标再删源。
func copyDelete(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if info.IsDir() {
		return fmt.Errorf("跨分区目录暂不支持: %s", src)
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := ioCopy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	if err := os.Remove(src); err != nil {
		return err
	}
	return nil
}

func ioCopy(dst *os.File, src *os.File) (int64, error) {
	return src.WriteTo(dst)
}
