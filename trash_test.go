package main

// trash_test.go — 核心逻辑单元测试

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFindMount(t *testing.T) {
	mounts := []mountInfo{
		{mountPoint: "/", device: "8:1"},
		{mountPoint: "/mnt/shared", device: "8:17"},
	}
	if m := findMount(mounts, "/mnt/shared/foo"); m == nil || m.mountPoint != "/mnt/shared" {
		t.Fatalf("want /mnt/shared, got %v", m)
	}
	if m := findMount(mounts, "/etc/passwd"); m == nil || m.mountPoint != "/" {
		t.Fatalf("want /, got %v", m)
	}
	if m := findMount(mounts, "/mnt/shared"); m == nil || m.mountPoint != "/mnt/shared" {
		t.Fatalf("want /mnt/shared exactly, got %v", m)
	}
}

func TestSameDevice(t *testing.T) {
	mounts := []mountInfo{
		{mountPoint: "/", device: "8:1"},
		{mountPoint: "/mnt/shared", device: "8:17"},
	}
	if !sameDevice(mounts, "/a", "/b") {
		t.Fatal("/a and /b should be same device")
	}
	if sameDevice(mounts, "/mnt/shared/a", "/root/b") {
		t.Fatal("cross-device should be detected")
	}
}

func TestIsProtected(t *testing.T) {
	mounts := []mountInfo{
		{mountPoint: "/", device: "8:1"},
		{mountPoint: "/mnt/shared", device: "8:17"},
	}
	cfg := defaultConfig()
	cases := []struct {
		path string
		want bool
	}{
		{"/", true},
		{"/bin", true},             // Protected 列表
		{"/usr", true},             // Protected 列表
		{"/mnt/shared", true},      // 挂载点本身
		{"/mnt/shared/foo", false}, // 挂载点子路径(可回收)
		{"/home/a1/file", false},   // 正常文件
		{"/etc/passwd", false},     // /etc 子路径可回收(只保护 /etc 本身)
	}
	for _, c := range cases {
		if got := isProtected(c.path, mounts, cfg); got != c.want {
			t.Errorf("isProtected(%q) = %v, want %v", c.path, got, c.want)
		}
	}
}

func TestConfigRoundtrip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir) // configPath 走 XDG
	cfg := defaultConfig()
	cfg.Mode = "unified"
	cfg.TrashDir = "/tmp/uni"
	cfg.Policy = "centralized"
	if err := saveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	got, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if got.Mode != "unified" || got.TrashDir != "/tmp/uni" || got.Policy != "centralized" {
		t.Fatalf("roundtrip mismatch: %+v", got)
	}
}

func TestLoadConfigDefault(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir()) // 空配置目录
	cfg, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Mode != "per-partition" || cfg.Policy != "move" {
		t.Fatalf("default mismatch: %+v", cfg)
	}
}

func TestUnescapeMount(t *testing.T) {
	if got := unescapeMount("/mnt/foo\\040bar"); got != "/mnt/foo bar" {
		t.Fatalf("unescape got %q", got)
	}
}

func TestHumanSize(t *testing.T) {
	if got := humanSize(0); got != "0B" {
		t.Fatalf("humanSize(0) = %q", got)
	}
	if got := humanSize(1024); got != "1.0K" {
		t.Fatalf("humanSize(1024) = %q", got)
	}
}

func TestDataDir(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "/tmp/xdgdata")
	if got := dataDir(); got != filepath.Join("/tmp/xdgdata", "rmguard") {
		t.Fatalf("dataDir = %q", got)
	}
	t.Setenv("XDG_DATA_HOME", "")
	home, _ := os.UserHomeDir()
	if got := dataDir(); got != filepath.Join(home, ".local", "share", "rmguard") {
		t.Fatalf("dataDir fallback = %q", got)
	}
}

// TestFindMountWindowsPath 覆盖 Windows 单卷降级：盘符路径须匹配 "/" 挂载点（自检补测）。
func TestFindMountWindowsPath(t *testing.T) {
	m := fallbackMounts() // [{"/", same}]
	if got := findMount(m, `C:\Users\a1\foo`); got == nil {
		t.Fatal("findMount 应匹配 Windows 盘符路径")
	}
	if !sameDevice(m, `C:\Users\a1\foo`, `C:\Users\a1\bar`) {
		t.Fatal("sameDevice 应 true (单卷)")
	}
	if !isDrivePath(`C:\Users\a1\foo`) {
		t.Fatal("isDrivePath(C:\\...) 应 true")
	}
	if isDrivePath(`/Users/a1/foo`) || isDrivePath(`C`) || isDrivePath(``) {
		t.Fatal("isDrivePath 对 Unix 路径/无冒号/空串应 false")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if d, err := trashDirFor(m, `C:\Users\a1\foo`); err != nil || d != filepath.Join(home, ".rmguard-trash") {
		t.Fatalf("trashDirFor err=%v d=%q (期望 %q)", err, d, filepath.Join(home, ".rmguard-trash"))
	}
}

// TestIsProtectedWindows 覆盖 Windows 系统目录保护（自检补测：默认 protected 含 C:\Windows 等）。
func TestIsProtectedWindows(t *testing.T) {
	cfg := Config{Protected: `C:\,C:\Windows,C:\Program Files,C:\Program Files (x86),C:\ProgramData`}
	m := fallbackMounts()
	for _, p := range []string{`C:\Windows`, `C:\Program Files`, `C:\ProgramData`} {
		if !isProtected(p, m, cfg) {
			t.Fatalf("%q 应受保护", p)
		}
	}
	if isProtected(`C:\Users\a1\foo`, m, cfg) {
		t.Fatal("C:\\Users\\a1\\foo 不应受保护")
	}
}
