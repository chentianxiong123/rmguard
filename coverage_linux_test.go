//go:build linux

package main

// coverage_linux_test.go — Linux 专属测试（mountinfo/挂载点）。

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadMountsError(t *testing.T) {
	old := mountInfoPath
	mountInfoPath = "/nonexistent/mountinfo"
	defer func() { mountInfoPath = old }()
	if _, err := readMounts(); err == nil {
		t.Fatal("读取失败应报错")
	}
}

func TestReadMountsShortLine(t *testing.T) {
	home := setupEnv(t)
	f := filepath.Join(home, "mountinfo")
	os.WriteFile(f, []byte("a b c\n"), 0o644) // < 5 字段 → 跳过
	old := mountInfoPath
	mountInfoPath = f
	defer func() { mountInfoPath = old }()
	mounts, err := readMounts()
	if err != nil {
		t.Fatal(err)
	}
	if len(mounts) != 0 {
		t.Fatalf("短行应跳过, got %v", mounts)
	}
}

func TestCmdUninstallRenameFail(t *testing.T) {
	_, restore := withFakeRm(t)
	defer restore()
	cmdInstall()
	old := renameFn
	renameFn = func(a, b string) error { return os.ErrPermission }
	defer func() { renameFn = old }()
	if got := captureFatal(t, func() { cmdUninstall() }); got == nil {
		t.Fatal("还原改名失败应 fatal")
	}
}

func TestUnescapeMount(t *testing.T) {
	if got := unescapeMount("/mnt/foo\\040bar"); got != "/mnt/foo bar" {
		t.Fatalf("unescape got %q", got)
	}
}
