package main

// mgr.go — 数据库驱动 list/restore/purge/status
// 清单在 SQLite(按删除时间排序)；垃圾文件在磁盘(分区桶/统一桶)。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// entry 是回收站的一条记录。
type entry struct {
	Orig  string `json:"orig"`  // 原路径
	Trash string `json:"trash"` // 回收站里的路径
	Time  string `json:"time"`  // 删除时间 RFC3339
	Size  int64  `json:"size"`  // 字节
}

// allTrashDirs 返回所有存在的回收目录（~/.rmguard-trash + 各挂载点 .rmguard-trash-* + 配置桶）。
func allTrashDirs() ([]string, error) {
	mounts, err := readMountsFn()
	if err != nil {
		mounts = fallbackMounts() // mountinfo 读失败（Termux/Android 受限等）→ 单卷降级，EXDEV 兜底
	}
	seen := map[string]bool{}
	var dirs []string
	add := func(d string) {
		if d != "" && !seen[d] {
			if _, err := os.Stat(d); err == nil {
				seen[d] = true
				dirs = append(dirs, d)
			}
		}
	}
	home, _ := os.UserHomeDir()
	if cfg, err := loadConfig(); err == nil && cfg.TrashDir != "" {
		add(cfg.TrashDir)
	}
	add(filepath.Join(home, ".rmguard-trash"))
	for _, m := range mounts {
		if m.mountPoint == "/" {
			continue
		}
		add(filepath.Join(m.mountPoint, fmt.Sprintf(".rmguard-trash-%d", currentUID())))
	}
	return dirs, nil
}

// cmdList 按删除时间排序列出全部条目。
func cmdList() {
	maybeAutoPurge() // 访问时按配置自动清理
	entries, err := loadAllEntries()
	if err != nil {
		fmt.Fprintln(os.Stderr, "读取数据库失败:", err)
		return
	}
	if len(entries) == 0 {
		fmt.Println("回收站为空")
		return
	}
	for _, e := range entries {
		fmt.Printf("  %s  <-  %s  (删于 %s)\n", e.Trash, e.Orig, e.Time)
	}
	fmt.Printf("共 %d 条\n", len(entries))
}

// cmdRestore 按名字/子串还原（目标已存在则拒绝覆盖）。返回退出码。
func cmdRestore(name string) int {
	if name == "" {
		fatal("用法: rmguard restore <名字>")
	}
	entries, err := loadAllEntries()
	if err != nil {
		fatal(err)
	}
	n := 0
	refused := 0
	for _, e := range entries {
		if !strings.Contains(e.Orig, name) && !strings.Contains(filepath.Base(e.Trash), name) {
			continue
		}
		// 目标已存在 → 拒绝（防覆盖真删原文件）
		if _, err := os.Lstat(e.Orig); err == nil {
			fmt.Fprintf(os.Stderr, "✗ 还原目标已存在, 拒绝覆盖: %s (需先处理目标)\n", e.Orig)
			refused++
			continue
		}
		if err := os.Rename(e.Trash, e.Orig); err != nil {
			if os.IsNotExist(err) {
				removeEntryByTrash(e.Trash)
				fmt.Fprintf(os.Stderr, "✗ 还原失败(文件已不在, 清理记录) %s\n", e.Trash)
			} else {
				fmt.Fprintf(os.Stderr, "还原失败 %s: %v\n", e.Trash, err)
			}
			refused++
			continue
		}
		removeEntryByTrash(e.Trash)
		fmt.Printf("✓ 还原 %s -> %s\n", e.Trash, e.Orig)
		n++
	}
	if n == 0 {
		fmt.Println("没有匹配的还原项")
	}
	if refused > 0 {
		return 1
	}
	return 0
}

// cmdPurge 真删（可选 --age N 天）。返回退出码。
func cmdPurge(ageDays int) int {
	entries, err := loadAllEntries()
	if err != nil {
		fatal(err)
	}
	cutoff := time.Time{}
	if ageDays > 0 {
		cutoff = time.Now().AddDate(0, 0, -ageDays)
	}
	n := 0
	failed := 0
	for _, e := range entries {
		if !cutoff.IsZero() {
			if t, err := time.Parse(time.RFC3339, e.Time); err == nil && t.After(cutoff) {
				continue
			}
		}
		// 回收站文件已被手动删掉（绕过 rmguard）→ 清理僵尸记录
		if _, err := os.Lstat(e.Trash); err != nil {
			removeEntryByTrash(e.Trash)
			fmt.Printf("✓ 清理僵尸记录(文件已不在): %s\n", e.Trash)
			n++
			continue
		}
		if err := os.RemoveAll(e.Trash); err == nil {
			removeEntryByTrash(e.Trash)
			fmt.Printf("✓ 已真删 %s\n", e.Trash)
			n++
		} else {
			fmt.Fprintf(os.Stderr, "✗ 真删失败 %s: %v\n", e.Trash, err)
			failed++
		}
	}
	fmt.Printf("共真删 %d 条\n", n)
	if failed > 0 {
		return 1
	}
	return 0
}

// cmdStatus 显示记录数与占用。
func cmdStatus() {
	maybeAutoPurge() // 访问时按配置自动清理
	var dbSize int64
	if entries, err := loadAllEntries(); err == nil {
		for _, e := range entries {
			dbSize += e.Size
		}
	}
	var diskSize int64
	dirs, _ := allTrashDirs()
	for _, d := range dirs {
		filepath.Walk(d, func(p string, info os.FileInfo, err error) error {
			if err == nil && !info.IsDir() && filepath.Base(p) != ".rmguard-index.jsonl" {
				diskSize += info.Size()
			}
			return nil
		})
	}
	fmt.Printf("回收站: %d 条记录, 记录大小 %s, 磁盘占用 %s\n",
		dbCount(), humanSize(dbSize), humanSize(diskSize))
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1fG", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1fM", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1fK", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%dB", n)
}
