package main

// terms_test.go — 使用条款门槛 + 确定性确认(install/purge/switch/config 破坏性门)

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunInstallNotAgreed(t *testing.T) {
	setupEnv(t)
	if code := run([]string{"install", "--yes"}); code != 1 {
		t.Fatalf("未同意应返回1, got %d", code)
	}
}

func TestRunInstallRefusedConfirm(t *testing.T) {
	setupEnv(t)
	cmdAgree()
	old := stdin
	stdin = strings.NewReader("n\n")
	defer func() { stdin = old }()
	if code := run([]string{"install"}); code != 1 {
		t.Fatalf("确认拒绝应返回1, got %d", code)
	}
}

func TestRunUninstallRefusedConfirm(t *testing.T) {
	setupEnv(t)
	cmdAgree()
	old := stdin
	stdin = strings.NewReader("n\n")
	defer func() { stdin = old }()
	if code := run([]string{"uninstall"}); code != 1 {
		t.Fatalf("确认拒绝应返回1, got %d", code)
	}
}

func TestRunPurgeNotAgreed(t *testing.T) {
	setupEnv(t)
	if code := run([]string{"purge", "--yes"}); code != 1 {
		t.Fatalf("未同意应返回1, got %d", code)
	}
}

func TestRunPurgeRefusedConfirm(t *testing.T) {
	setupEnv(t)
	cmdAgree()
	old := stdin
	stdin = strings.NewReader("n\n")
	defer func() { stdin = old }()
	if code := run([]string{"purge"}); code != 1 {
		t.Fatalf("确认拒绝应返回1, got %d", code)
	}
}

func TestRunSwitchRefusedConfirm(t *testing.T) {
	setupEnv(t)
	cmdAgree()
	old := stdin
	stdin = strings.NewReader("n\n")
	defer func() { stdin = old }()
	if code := run([]string{"switch", "unified"}); code != 1 {
		t.Fatalf("确认拒绝应返回1, got %d", code)
	}
}

func TestRunConfigDangerousNotAgreed(t *testing.T) {
	setupEnv(t)
	if code := run([]string{"config", "policy=passthrough"}); code != 1 {
		t.Fatalf("未同意应返回1, got %d", code)
	}
}

func TestRunAgreeTerms(t *testing.T) {
	setupEnv(t)
	if code := run([]string{"agree"}); code != 0 {
		t.Fatal("agree:", code)
	}
	if !isAgreed() {
		t.Fatal("agree 后应已同意")
	}
	if code := run([]string{"terms"}); code != 0 {
		t.Fatal("terms:", code)
	}
}

func TestConfirm(t *testing.T) {
	setupEnv(t)
	old := stdin
	defer func() { stdin = old }()
	if !confirm("x", true) {
		t.Fatal("yes=true 应直接通过")
	}
	stdin = strings.NewReader("y\n")
	if !confirm("x", false) {
		t.Fatal("stdin y 应通过")
	}
	stdin = strings.NewReader("yes\n")
	if !confirm("x", false) {
		t.Fatal("stdin yes 应通过")
	}
	stdin = strings.NewReader("n\n")
	if confirm("x", false) {
		t.Fatal("stdin n 应拒绝")
	}
	stdin = strings.NewReader("\n")
	if confirm("x", false) {
		t.Fatal("空默认 No")
	}
}

func TestStripYes(t *testing.T) {
	rest, yes := stripYes([]string{"--age", "7", "--yes"})
	if !yes || len(rest) != 2 || rest[0] != "--age" || rest[1] != "7" {
		t.Fatalf("stripYes --yes: %v %v", rest, yes)
	}
	rest, yes = stripYes([]string{"-y", "x"})
	if !yes || len(rest) != 1 || rest[0] != "x" {
		t.Fatalf("stripYes -y: %v %v", rest, yes)
	}
	rest, yes = stripYes([]string{"a"})
	if yes || len(rest) != 1 || rest[0] != "a" {
		t.Fatalf("stripYes none: %v %v", rest, yes)
	}
}

func TestDangerousConfigKV(t *testing.T) {
	cases := []struct {
		kv   string
		want bool
	}{
		{"policy=passthrough", true},
		{"policy=move", false},
		{"policy=centralized", false},
		{"cross=true", true},
		{"cross=false", false},
		{"auto-purge-age=30", true},
		{"auto-purge-age=0", false},
		{"auto-purge-size=10G", true},
		{"auto-purge-size=100M", true},
		{"auto-purge-size=0", false},
		{"mode=unified", false},
		{"trash-dir=/x", false},
	}
	for _, c := range cases {
		if got := dangerousConfigKV(c.kv); got != c.want {
			t.Fatalf("%s: got %v want %v", c.kv, got, c.want)
		}
	}
}

func TestRequireAgreed(t *testing.T) {
	setupEnv(t)
	if requireAgreed("x") {
		t.Fatal("未同意应 false")
	}
	cmdAgree()
	if !requireAgreed("x") {
		t.Fatal("同意后应 true")
	}
}

func TestCmdAgreeMkdirError(t *testing.T) {
	home := setupEnv(t)
	os.WriteFile(filepath.Join(home, ".config"), []byte("x"), 0o644) // .config 是文件
	if got := captureFatal(t, func() { cmdAgree() }); got == nil {
		t.Fatal("MkdirAll 失败应 fatal")
	}
}

func TestCmdAgreeWriteError(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root 不受权限限制, 跳过")
	}
	home := setupEnv(t)
	cfgDir := filepath.Join(home, ".config", "rmguard")
	os.MkdirAll(cfgDir, 0o700)
	os.Chmod(cfgDir, 0o555) // 只读 → WriteFile 失败
	defer os.Chmod(cfgDir, 0o755)
	if got := captureFatal(t, func() { cmdAgree() }); got == nil {
		t.Fatal("WriteFile 失败应 fatal")
	}
}
