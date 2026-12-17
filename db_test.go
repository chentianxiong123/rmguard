package main

// db_test.go — DB + put/restore/auto-purge + 配置

import (
	"os"
	"path/filepath"
	"testing"
)

// setupEnv 把 HOME/XDG 指到根文件系统上的临时目录（真实 home 子目录，避免 /tmp 独立挂载干扰）。
func setupEnv(t *testing.T) string {
	t.Helper()
	realHome, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	home, err := os.MkdirTemp(realHome, ".rmguard-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	// 重置包级 DB 缓存，让每个测试用独立库
	db = nil
	dbFailed = false
	return home
}

func TestPutRestorePurge(t *testing.T) {
	home := setupEnv(t)
	cfg, _ := loadConfig()
	f := filepath.Join(home, "f1")
	if err := os.WriteFile(f, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := put(f, cfg); err != nil {
		t.Fatal(err)
	}
	trashF := filepath.Join(home, ".rmguard-trash", "f1")
	if _, err := os.Stat(trashF); err != nil {
		t.Fatal("not in trash:", err)
	}
	entries, err := loadAllEntries()
	if err != nil || len(entries) != 1 {
		t.Fatalf("want 1 entry, got %d (err=%v)", len(entries), err)
	}
	if entries[0].Orig != f || entries[0].Size != 5 {
		t.Fatalf("entry mismatch: %+v", entries[0])
	}
	// 还原
	if err := os.Rename(entries[0].Trash, entries[0].Orig); err != nil {
		t.Fatal(err)
	}
	removeEntryByTrash(entries[0].Trash)
	if _, err := os.Stat(f); err != nil {
		t.Fatal("restore failed:", err)
	}
	// 还原后 DB 清空
	if n, _ := loadAllEntries(); len(n) != 0 {
		t.Fatalf("want 0 after restore, got %d", len(n))
	}
	// 再删再真删
	if err := put(f, cfg); err != nil {
		t.Fatal(err)
	}
	entries, _ = loadAllEntries()
	if len(entries) != 1 {
		t.Fatalf("want 1, got %d", len(entries))
	}
	if err := os.RemoveAll(entries[0].Trash); err != nil {
		t.Fatal(err)
	}
	removeEntryByTrash(entries[0].Trash)
	if n, _ := loadAllEntries(); len(n) != 0 {
		t.Fatalf("want 0 after purge, got %d", len(n))
	}
}

func TestPutProtectedRefused(t *testing.T) {
	home := setupEnv(t)
	cfg, _ := loadConfig()
	// / 拒绝
	if err := put("/", cfg); err == nil {
		t.Fatal("put / should be refused")
	}
	// 受保护路径
	_ = home
}

func TestMaybeAutoPurgeSize(t *testing.T) {
	home := setupEnv(t)
	cfg, _ := loadConfig()
	// 3 个 5B 文件
	for i := 0; i < 3; i++ {
		f := filepath.Join(home, "g"+string(rune('a'+i)))
		os.WriteFile(f, []byte("11111"), 0o644)
		if err := put(f, cfg); err != nil {
			t.Fatal(err)
		}
	}
	entries, _ := loadAllEntries()
	if len(entries) != 3 {
		t.Fatalf("want 3, got %d", len(entries))
	}
	// 开启 12B 容量自动清理(超就清最旧)
	cfg.AutoPurgeSize = 12
	if err := saveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	maybeAutoPurge()
	entries, _ = loadAllEntries()
	// 3*5=15B > 12B → 清掉最旧的1个(15-5=10 <= 12) → 剩2
	if len(entries) != 2 {
		t.Fatalf("after auto-purge want 2, got %d", len(entries))
	}
	// 关闭回默认
	cfg.AutoPurgeSize = 0
	saveConfig(cfg)
}

func TestParseSize(t *testing.T) {
	cases := map[string]int64{
		"":      0,
		"0":     0,
		"10G":   10 << 30,
		"100M":  100 << 20,
		"512K":  512 << 10,
		"1024":  1024,
		"abc":   0,
		"10x":   0,
	}
	for s, want := range cases {
		if got := parseSize(s); got != want {
			t.Errorf("parseSize(%q) = %d, want %d", s, got, want)
		}
	}
}

func TestCmdConfigSetGet(t *testing.T) {
	setupEnv(t)
	cmdConfig([]string{"policy=centralized", "auto-purge-age=7", "auto-purge-size=1G"})
	cfg, _ := loadConfig()
	if cfg.Policy != "centralized" || cfg.AutoPurgeAge != 7 || cfg.AutoPurgeSize != 1<<30 {
		t.Fatalf("config set mismatch: %+v", cfg)
	}
	// 非法 policy 不生效
	cmdConfig([]string{"policy=bogus"})
	cfg, _ = loadConfig()
	if cfg.Policy != "centralized" {
		t.Fatalf("bogus policy should not change: %+v", cfg)
	}
}
