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

// isProtected 判断路径是否禁止删除：根目录 / 挂载点本身 / 配置 Protected 列表(精确匹配)。
// 只保护"删除整棵/整个挂载"的灾难；子路径（如 /usr/local/bin/x）允许进回收站（可恢复）。
func isProtected(path string, mounts []mountInfo, cfg Config) bool {
	clean := filepath.Clean(path)
	if clean == "/" || clean == "." || clean == ".." {
		return true
	}
	// 挂载点本身（含根挂载点以外的任何挂载点，如 /mnt/shared、/home）
	if mnt := findMount(mounts, clean); mnt != nil && clean == mnt.mountPoint {
		return true
	}
	// 受保护列表（精确匹配，用户可扩展）
	for _, p := range strings.Split(cfg.Protected, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if clean == filepath.Clean(p) {
			return true
		}
	}
	return false
}

// put 把 path 移进回收站。策略与位置全部由 cfg(配置文件)决定：
//   - mode=per-partition: 回收站建在文件所在分区（同分区 rename 原子）
//   - mode=unified: 用 cfg.TrashDir 作为唯一回收站；文件跨分区默认拒绝(cfg.Cross 可选)
//   - 受保护路径(根/挂载点/Protected) 拒绝删除
func put(path string, cfg Config) error {
	// 相对路径(如 rm foo) 解析为绝对，否则分区监测/挂载匹配失效
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	mounts, err := readMountsFn()
	if err != nil {
		mounts = fallbackMounts() // 同 mgr：mountinfo 受限（Termux/Android）→ 单卷降级
	}
	if _, err := os.Lstat(path); err != nil {
		return err
	}
	if isProtected(path, mounts, cfg) {
		return fmt.Errorf("受保护路径, 拒绝删除: %s", path)
	}
	mode, trashDir, allowCross := cfg.Mode, cfg.TrashDir, cfg.Cross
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
		// 仅 per-partition 自动桶降级（挂载点不可写：Termux/Android /data、只读挂载点等）
		// → 用户 home 桶；unified 显式 TrashDir 失败不掩盖（报错）。
		if mode != "per-partition" {
			return fmt.Errorf("创建回收目录失败 %s: %w", trashDir, err)
		}
		home, _ := os.UserHomeDir()
		alt := filepath.Join(home, ".rmguard-trash")
		if alt == trashDir {
			return fmt.Errorf("创建回收目录失败 %s: %w", trashDir, err)
		}
		if err2 := os.MkdirAll(alt, 0o700); err2 != nil {
			return fmt.Errorf("创建回收目录失败 %s: %w", trashDir, err)
		}
		trashDir = alt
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

// readlinkFn 是可注入的 os.Readlink（测试可模拟失败）。
var readlinkFn = os.Readlink

// ioCopyFn 是可注入的 ioCopy（测试可模拟拷贝失败）。
var ioCopyFn = ioCopy

// copyDelete 跨分区兜底：拷贝到目标再删源，并尽量保留元数据(权限/时间戳/符号链接)。
func copyDelete(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	// 符号链接：重建链接，不拷贝内容
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := readlinkFn(src)
		if err != nil {
			return err
		}
		if err := os.Symlink(target, dst); err != nil {
			return err
		}
		// 保留 lchown 由父目录处理（符号链接属主一般不要求）
		return os.Remove(src)
	}
	if info.IsDir() {
		return fmt.Errorf("跨分区目录暂不支持: %s (需递归拷贝)", src)
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := ioCopyFn(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	// 保留权限与时间戳（rename 本来就保留；拷贝需显式）
	os.Chmod(dst, info.Mode().Perm())
	os.Chtimes(dst, info.ModTime(), info.ModTime())
	return os.Remove(src)
}

func ioCopy(dst *os.File, src *os.File) (int64, error) {
	return src.WriteTo(dst)
}
