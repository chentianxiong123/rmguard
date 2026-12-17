package main

// cleanup.go — 垃圾清理政策 + 统计。
//
// 哲学：rmguard 的存在意义是"永不自动销毁数据"。
//   - 默认手动：只有 purge 显式真删，任何数据不自动消失。
//   - 可选自动(显式开启)：auto-purge-age=N天 / auto-purge-size=10G，
//     在访问时(put/list/status)顺带清过期/超容量，从最旧开始。
//     无后台守护进程、无 cron，安全可控。

import (
	"fmt"
	"os"
	"time"
)

// maybeAutoPurge 按配置自动清理（访问时调用；配置为 0 则不动）。
func maybeAutoPurge() {
	cfg, _ := loadConfig()
	if cfg.AutoPurgeAge <= 0 && cfg.AutoPurgeSize <= 0 {
		return
	}
	entries, err := loadAllEntries()
	if err != nil {
		return
	}
	cutoff := time.Time{}
	if cfg.AutoPurgeAge > 0 {
		cutoff = time.Now().AddDate(0, 0, -cfg.AutoPurgeAge)
	}
	var total int64
	for _, e := range entries {
		total += e.Size
	}
	purged := 0
	for _, e := range entries {
		old := false
		if !cutoff.IsZero() {
			if t, err := time.Parse(time.RFC3339, e.Time); err == nil && t.Before(cutoff) {
				old = true
			}
		}
		over := cfg.AutoPurgeSize > 0 && total > cfg.AutoPurgeSize
		if !old && !over {
			continue
		}
		if err := os.RemoveAll(e.Trash); err == nil {
			removeEntryByTrash(e.Trash)
			total -= e.Size
			purged++
			fmt.Fprintf(os.Stderr, "⚠ 自动清理(政策): %s (删于 %s)\n", e.Trash, e.Time)
		}
	}
	if purged > 0 {
		fmt.Fprintf(os.Stderr, "⚠ 自动清理: 共真删 %d 条\n", purged)
	}
}

// cmdStats 统计回收站（总数/大小/按天）。
func cmdStats() {
	entries, err := loadAllEntries()
	if err != nil {
		fatal(err)
	}
	var totalSize int64
	byDay := map[string]int{}
	for _, e := range entries {
		totalSize += e.Size
		if t, err := time.Parse(time.RFC3339, e.Time); err == nil {
			byDay[t.Format("2006-01-02")]++
		}
	}
	fmt.Printf("回收站统计: %d 条, %s\n", len(entries), humanSize(totalSize))
	if len(byDay) == 0 {
		fmt.Println("(空)")
		return
	}
	fmt.Println("按删除日期:")
	for d, n := range byDay {
		fmt.Printf("  %s: %d 条\n", d, n)
	}
}
