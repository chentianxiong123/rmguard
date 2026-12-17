package main

// mgr.go — 边车元数据 + list/restore/purge/status

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// entry 是回收站的一条记录（边车）。
type entry struct {
	Orig  string `json:"orig"`  // 原路径
	Trash string `json:"trash"` // 回收站里的路径
	Time  string `json:"time"`  // 删除时间 RFC3339
}

// indexPath 返回回收目录的边车索引文件路径。
func indexPath(trashDir string) string {
	return filepath.Join(trashDir, ".rmguard-index.jsonl")
}

// recordMove 追加一条边车记录。
func recordMove(orig, trash string) error {
	e := entry{Orig: orig, Trash: trash, Time: time.Now().Format(time.RFC3339)}
	b, _ := json.Marshal(e)
	f, err := os.OpenFile(indexPath(filepath.Dir(trash)), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(b, '\n'))
	return err
}

// loadEntries 读取某回收目录的所有记录。
func loadEntries(trashDir string) ([]entry, error) {
	f, err := os.Open(indexPath(trashDir))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	var entries []entry
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var e entry
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			entries = append(entries, e)
		}
	}
	return entries, sc.Err()
}

// allTrashDirs 返回所有存在的回收目录（~/.rmguard-trash + 各挂载点 .rmguard-trash-*）。
func allTrashDirs() ([]string, error) {
	mounts, err := readMounts()
	if err != nil {
		return nil, err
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
	// 配置指定的统一回收站也要纳入扫描
	if cfg, err := loadConfig(); err == nil && cfg.TrashDir != "" {
		add(cfg.TrashDir)
	}
	add(filepath.Join(home, ".rmguard-trash"))
	for _, m := range mounts {
		if m.mountPoint == "/" {
			continue
		}
		add(filepath.Join(m.mountPoint, fmt.Sprintf(".rmguard-trash-%d", os.Getuid())))
	}
	return dirs, nil
}

// cmdList 列出所有回收站条目。
func cmdList() {
	dirs, err := allTrashDirs()
	if err != nil {
		fatal(err)
	}
	total := 0
	for _, d := range dirs {
		entries, err := loadEntries(d)
		if err != nil || len(entries) == 0 {
			continue
		}
		fmt.Printf("回收站: %s\n", d)
		for _, e := range entries {
			fmt.Printf("  %s  <-  %s  (删于 %s)\n", e.Trash, e.Orig, e.Time)
			total++
		}
	}
	if total == 0 {
		fmt.Println("回收站为空")
	}
	fmt.Printf("共 %d 条\n", total)
}

// cmdRestore 按名字/子串还原。
func cmdRestore(name string) {
	if name == "" {
		fatal("用法: rmguard restore <名字>")
	}
	dirs, _ := allTrashDirs()
	n := 0
	for _, d := range dirs {
		entries, _ := loadEntries(d)
		for i, e := range entries {
			if !strings.Contains(e.Orig, name) && !strings.Contains(filepath.Base(e.Trash), name) {
				continue
			}
			if err := os.Rename(e.Trash, e.Orig); err != nil {
				fmt.Fprintf(os.Stderr, "还原失败 %s: %v\n", e.Trash, err)
				continue
			}
			// 从索引移除
			removeEntry(d, i, e)
			fmt.Printf("✓ 还原 %s -> %s\n", e.Trash, e.Orig)
			n++
		}
	}
	if n == 0 {
		fmt.Println("没有匹配的还原项")
	}
}

// cmdPurge 真删（可选 --age N 天）。
func cmdPurge(ageDays int) {
	dirs, _ := allTrashDirs()
	cutoff := time.Time{}
	if ageDays > 0 {
		cutoff = time.Now().AddDate(0, 0, -ageDays)
	}
	n := 0
	for _, d := range dirs {
		entries, _ := loadEntries(d)
		kept := entries[:0]
		for _, e := range entries {
			if !cutoff.IsZero() {
				if t, err := time.Parse(time.RFC3339, e.Time); err == nil && t.After(cutoff) {
					kept = append(kept, e)
					continue
				}
			}
			if err := os.Remove(e.Trash); err == nil {
				fmt.Printf("✓ 已真删 %s\n", e.Trash)
				n++
			} else {
				kept = append(kept, e)
			}
		}
		writeEntries(d, kept)
	}
	fmt.Printf("共真删 %d 条\n", n)
}

// cmdStatus 显示各回收站占用。
func cmdStatus() {
	dirs, _ := allTrashDirs()
	for _, d := range dirs {
		var size int64
		filepath.Walk(d, func(p string, info os.FileInfo, err error) error {
			if err == nil && !info.IsDir() && filepath.Base(p) != ".rmguard-index.jsonl" {
				size += info.Size()
			}
			return nil
		})
		entries, _ := loadEntries(d)
		fmt.Printf("%s: %d 条, %s\n", d, len(entries), humanSize(size))
	}
}

func removeEntry(dir string, idx int, e entry) {
	entries, _ := loadEntries(dir)
	var kept []entry
	for i, x := range entries {
		if i != idx {
			kept = append(kept, x)
		}
	}
	writeEntries(dir, kept)
}

func writeEntries(dir string, entries []entry) {
	f, err := os.OpenFile(indexPath(dir), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	for _, e := range entries {
		b, _ := json.Marshal(e)
		f.Write(append(b, '\n'))
	}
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
