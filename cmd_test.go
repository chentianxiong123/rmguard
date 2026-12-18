package main

// cmd_test.go — 命令层测试（list/restore/purge/switch/rm）

import (
	"os"
	"path/filepath"
	"testing"
)

func putTestFile(t *testing.T, home, name string) {
	t.Helper()
	f := filepath.Join(home, name)
	if err := os.WriteFile(f, []byte("12345"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, _ := loadConfig()
	if err := put(f, cfg); err != nil {
		t.Fatal(err)
	}
}

func TestCmdListRestorePurge(t *testing.T) {
	home := setupEnv(t)
	putTestFile(t, home, "a")
	putTestFile(t, home, "b")

	// list: 2 条
	if n, _ := loadAllEntries(); len(n) != 2 {
		t.Fatalf("want 2 entries, got %d", len(n))
	}
	// restore a
	cmdRestore("a")
	if _, err := os.Stat(filepath.Join(home, "a")); err != nil {
		t.Fatal("restore a failed:", err)
	}
	// purge 剩 b
	cmdPurge(0)
	if n, _ := loadAllEntries(); len(n) != 0 {
		t.Fatalf("want 0 after purge, got %d", len(n))
	}
}

func TestCmdRestoreOverwriteRefused(t *testing.T) {
	home := setupEnv(t)
	putTestFile(t, home, "c")
	// 目标重新存在
	if err := os.WriteFile(filepath.Join(home, "c"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmdRestore("c") // 应拒绝, 文件仍在桶
	if n, _ := loadAllEntries(); len(n) != 1 {
		t.Fatalf("want 1 (refused), got %d", len(n))
	}
}

func TestCmdPurgeAge(t *testing.T) {
	home := setupEnv(t)
	putTestFile(t, home, "d")
	// 把 deleted_at 改成 10 天前
	d, _ := openDB()
	old := "2020-01-01T00:00:00Z"
	d.Exec("UPDATE trash SET deleted_at=? WHERE orig=?", old, filepath.Join(home, "d"))
	cmdPurge(7) // --age 7 天: 10天前 → 应清
	if n, _ := loadAllEntries(); len(n) != 0 {
		t.Fatalf("want 0 after age purge, got %d", len(n))
	}
}

func TestCmdSwitchMigrate(t *testing.T) {
	home := setupEnv(t)
	// 用 unified 放一个
	cfg, _ := loadConfig()
	cfg.Mode = "unified"
	cfg.TrashDir = filepath.Join(home, "uni")
	if err := saveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(home, "x")
	os.WriteFile(f, []byte("12345"), 0o644)
	if err := put(f, cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, "uni", "x")); err != nil {
		t.Fatal("not in unified trash:", err)
	}
	// 切到 per-partition → x 迁到 ~/.rmguard-trash
	cmdSwitch("per-partition")
	if _, err := os.Stat(filepath.Join(home, ".rmguard-trash", "x")); err != nil {
		t.Fatal("switch didn't migrate:", err)
	}
	// 配置已改
	if cfg2, _ := loadConfig(); cfg2.Mode != "per-partition" {
		t.Fatalf("mode not switched: %+v", cfg2)
	}
}

func TestCmdRmPolicy(t *testing.T) {
	home := setupEnv(t)
	// move 策略 → 进桶
	cfg, _ := loadConfig()
	cfg.Policy = "move"
	saveConfig(cfg)
	os.WriteFile(filepath.Join(home, "m1"), []byte("12345"), 0o644)
	cmdRm([]string{filepath.Join(home, "m1")})
	if _, err := os.Stat(filepath.Join(home, ".rmguard-trash", "m1")); err != nil {
		t.Fatal("move policy didn't trash:", err)
	}
	// centralized → 统一桶+跨区
	cfg.Policy = "centralized"
	cfg.TrashDir = filepath.Join(home, "uni2")
	saveConfig(cfg)
	os.WriteFile(filepath.Join(home, "m2"), []byte("12345"), 0o644)
	cmdRm([]string{filepath.Join(home, "m2")})
	if _, err := os.Stat(filepath.Join(home, "uni2", "m2")); err != nil {
		t.Fatal("centralized didn't trash:", err)
	}
}

func TestCmdStatusStats(t *testing.T) {
	home := setupEnv(t)
	putTestFile(t, home, "s1")
	putTestFile(t, home, "s2")
	// status/stats 不报错即可
	cmdStatus()
	cmdStats()
}

func TestCmdPurgeZombie(t *testing.T) {
	home := setupEnv(t)
	putTestFile(t, home, "z1")
	// 绕过 rmguard 手动删桶文件 → 僵尸记录
	if err := os.Remove(filepath.Join(home, ".rmguard-trash", "z1")); err != nil {
		t.Fatal(err)
	}
	cmdPurge(0) // 应清理僵尸记录
	if n, _ := loadAllEntries(); len(n) != 0 {
		t.Fatalf("want 0 after zombie purge, got %d", len(n))
	}
}

func TestIsRmFlag(t *testing.T) {
	// 组合/单短选项 → 选项
	for _, s := range []string{"-rf", "-r", "-f", "-i", "-rfi", "-R", "-d", "-v"} {
		if !isRmFlag(s) {
			t.Errorf("%q should be a flag", s)
		}
	}
	// 长选项 → 选项
	for _, s := range []string{"--recursive", "--force", "--interactive", "--verbose"} {
		if !isRmFlag(s) {
			t.Errorf("%q should be a flag", s)
		}
	}
	// 非选项/未知短组合 → 路径(处理 -foo 文件名)
	for _, s := range []string{"-foo", "-x", "file", ""} {
		if isRmFlag(s) {
			t.Errorf("%q should NOT be a flag", s)
		}
	}
}

// TestCmdRmRefuse 覆盖 refuse 策略：删除请求被拒，文件纹丝不动，返回非零。
func TestCmdRmRefuse(t *testing.T) {
	home := setupEnv(t)
	f := filepath.Join(home, "refuse.txt")
	if err := os.WriteFile(f, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, _ := loadConfig()
	cfg.Policy = "refuse"
	if err := saveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	code := cmdRm([]string{f})
	if code != 1 {
		t.Fatalf("refuse 应返回 1, got %d", code)
	}
	if _, err := os.Stat(f); err != nil {
		t.Fatalf("refuse 后文件应不动, err=%v", err)
	}
	// 回收站不应有新记录
	if n, _ := loadAllEntries(); len(n) != 0 {
		t.Fatalf("refuse 后回收站记录应 0, got %d", len(n))
	}
}

// TestParseRmArgs 覆盖参数解析：路径提取 + 选项更新 cfg（putArgs/refuse 共用）。
func TestParseRmArgs(t *testing.T) {
	cfg := defaultConfig()
	paths, cfg2 := parseRmArgs([]string{"--cross", "--policy", "refuse", "-rf", "/a", "/b"}, cfg)
	if len(paths) != 2 || paths[0] != "/a" || paths[1] != "/b" {
		t.Fatalf("paths = %v", paths)
	}
	if !cfg2.Cross || cfg2.Policy != "refuse" {
		t.Fatalf("cfg2 = %+v", cfg2)
	}
}

// TestConfigPolicyRefuse 覆盖 config policy=refuse 合法（loadConfig 不回落 move）。
func TestConfigPolicyRefuse(t *testing.T) {
	setupEnv(t)
	cfg, _ := loadConfig()
	cfg.Policy = "refuse"
	if err := saveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	got, _ := loadConfig()
	if got.Policy != "refuse" {
		t.Fatalf("policy=refuse 应保留, got %q", got.Policy)
	}
}

// TestCmdConfigRefuse 覆盖 cmdConfig 设置 policy=refuse（不回落 move）。
func TestCmdConfigRefuse(t *testing.T) {
	setupEnv(t)
	cmdConfig([]string{"policy=refuse"})
	got, _ := loadConfig()
	if got.Policy != "refuse" {
		t.Fatalf("cmdConfig policy=refuse 应生效, got %q", got.Policy)
	}
}

// TestParsePwshArgs 覆盖 pwsh 参数解析（-Command/-File/-EncodedCommand 提取，其余保留）。
func TestParsePwshArgs(t *testing.T) {
	// 典型 DSH 调用：pwsh -NoLogo -NoProfile -NonInteractive -Command <cmd>
	cmd, file, enc, keep := parsePwshArgs([]string{
		"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", "Remove-Item x",
	})
	if cmd != "Remove-Item x" || file != "" || enc != "" {
		t.Fatalf("解析错误: cmd=%q file=%q enc=%q", cmd, file, enc)
	}
	if len(keep) != 3 || keep[0] != "-NoLogo" || keep[1] != "-NoProfile" || keep[2] != "-NonInteractive" {
		t.Fatalf("keep 应保留 -NoLogo/-NoProfile/-NonInteractive: %v", keep)
	}
	// -File
	_, file, _, _ = parsePwshArgs([]string{"-File", "C:\\a.ps1"})
	if file != "C:\\a.ps1" {
		t.Fatalf("-File 解析错误: %q", file)
	}
	// -EncodedCommand
	_, _, enc, _ = parsePwshArgs([]string{"-EncodedCommand", "AAAA"})
	if enc != "AAAA" {
		t.Fatalf("-EncodedCommand 解析错误: %q", enc)
	}
}

// TestEncodedCommandRoundTrip -EncodedCommand UTF-16LE 编解码往返。
func TestEncodedCommandRoundTrip(t *testing.T) {
	orig := "Remove-Item C:\\x -Force"
	enc := encodeBase64(orig)
	if dec := decodeBase64(enc); dec != orig {
		t.Fatalf("往返不一致: got %q want %q", dec, orig)
	}
}
