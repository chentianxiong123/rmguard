package main

// switch.go — 切换模式，并检查回收条目位置是否要同步到新模式的位置。

import (
	"fmt"
	"os"
	"path/filepath"
)

// trashEntry 是带所属回收目录的条目。
type trashEntry struct {
	Dir string // 条目当前所在回收目录
	E   entry  // 条目
}

// collectAllEntries 收集所有回收目录的全部条目。
func collectAllEntries() ([]trashEntry, error) {
	dirs, err := allTrashDirs()
	if err != nil {
		return nil, err
	}
	var out []trashEntry
	for _, d := range dirs {
		entries, _ := loadEntries(d)
		for _, e := range entries {
			out = append(out, trashEntry{Dir: d, E: e})
		}
	}
	return out, nil
}

// targetTrashDir 返回某原路径在指定模式下应处的回收目录。
func targetTrashDir(mode string, cfg Config, orig string) (string, error) {
	if mode == "unified" {
		dir := cfg.TrashDir
		if dir == "" {
			home, _ := os.UserHomeDir()
			dir = filepath.Join(home, ".rmguard-trash")
		}
		return dir, nil
	}
	mounts, err := readMounts()
	if err != nil {
		return "", err
	}
	return trashDirFor(mounts, orig)
}

// cmdSwitch 切换模式并同步位置。
func cmdSwitch(newMode string) {
	if newMode != "per-partition" && newMode != "unified" {
		fatal("用法: rmguard switch per-partition|unified")
	}
	cfg, _ := loadConfig()
	if cfg.Mode == newMode {
		fmt.Printf("已是 %s 模式\n", newMode)
		return
	}
	entries, _ := collectAllEntries()
	fmt.Printf("当前 %s -> 切换 %s。现有 %d 条回收记录。\n", cfg.Mode, newMode, len(entries))

	moved, stayed, need := 0, 0, 0
	for _, te := range entries {
		target, err := targetTrashDir(newMode, cfg, te.E.Orig)
		if err != nil {
			fmt.Fprintf(os.Stderr, "✗ %s: 定位新回收目录失败: %v\n", te.E.Trash, err)
			need++
			continue
		}
		// 已在目标位置 -> 保持
		if filepath.Dir(te.E.Trash) == target {
			stayed++
			continue
		}
		os.MkdirAll(target, 0o700)
		dest := filepath.Join(target, filepath.Base(te.E.Trash))
		if _, err := os.Lstat(dest); err == nil {
			dest = filepath.Join(target, filepath.Base(te.E.Trash)+".migrate")
		}
		if err := os.Rename(te.E.Trash, dest); err != nil {
			fmt.Fprintf(os.Stderr, "✗ 移动失败(可能跨分区) %s: %v\n", te.E.Trash, err)
			need++
			continue
		}
		// 更新索引: 从旧目录移除, 写入新目录
		removeEntryByPath(te.Dir, te.E)
		recordMove(te.E.Orig, dest)
		moved++
	}
	cfg.Mode = newMode
	saveConfig(cfg)
	fmt.Printf("✓ 已切换到 %s 模式: 移动 %d, 已在位 %d, 需人工处理 %d\n", newMode, moved, stayed, need)
}

// removeEntryByPath 从目录索引里移除指定条目。
func removeEntryByPath(dir string, e entry) {
	entries, _ := loadEntries(dir)
	var kept []entry
	for _, x := range entries {
		if x.Trash != e.Trash {
			kept = append(kept, x)
		}
	}
	writeEntries(dir, kept)
}
