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

// collectAllEntries 收集所有回收条目（来自 DB）。
func collectAllEntries() ([]trashEntry, error) {
	entries, err := loadAllEntries()
	if err != nil {
		return nil, err
	}
	var out []trashEntry
	for _, e := range entries {
		out = append(out, trashEntry{Dir: filepath.Dir(e.Trash), E: e})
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
	mounts, err := readMountsFn()
	if err != nil {
		return "", err
	}
	return trashDirFor(mounts, orig)
}

// cmdSwitch 切换模式并同步位置（更新 DB 里的 trash_path）。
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
		// 更新 DB: 删除旧记录, 写入新位置
		removeEntryByTrash(te.E.Trash)
		recordMove(te.E.Orig, dest)
		moved++
	}
	cfg.Mode = newMode
	saveConfig(cfg)
	fmt.Printf("✓ 已切换到 %s 模式: 移动 %d, 已在位 %d, 需人工处理 %d\n", newMode, moved, stayed, need)
}
