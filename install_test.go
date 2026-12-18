package main

// install_test.go — 安装/卸载/透传/状态 + run 分发

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// captureFatal 覆盖 fatal 捕获错误（不退出进程）。返回捕获到的值。
func captureFatal(t *testing.T, fn func()) (got any) {
	t.Helper()
	oldFatal := fatal
	fatal = func(v any) { got = v; panic("fatal-captured") }
	defer func() {
		fatal = oldFatal
		if r := recover(); r != nil && r != "fatal-captured" {
			t.Fatalf("unexpected panic: %v", r)
		}
	}()
	fn()
	return
}

// withFakeRm 把安装路径指向临时假 rm。
func withFakeRm(t *testing.T) (fakeRm string, restore func()) {
	t.Helper()
	home := setupEnv(t)
	binDir := filepath.Join(home, "bin")
	os.MkdirAll(binDir, 0o755)
	fakeRm = filepath.Join(binDir, "rm")
	os.WriteFile(fakeRm, []byte("#!/bin/sh\necho fake-rm\n"), 0o755)
	oldPaths, oldBin := rmPaths, installBinDir
	rmPaths = []string{fakeRm}
	installBinDir = filepath.Join(home, "usr-local-bin")
	restore = func() { rmPaths, installBinDir = oldPaths, oldBin }
	return fakeRm, restore
}

func TestInstallUninstallRoundtrip(t *testing.T) {
	fakeRm, restore := withFakeRm(t)
	defer restore()

	cmdInstall()
	b, _ := os.ReadFile(fakeRm)
	if !strings.Contains(string(b), wrapperMarker) {
		t.Fatal("install: fake rm 不是包装")
	}
	if _, err := os.Stat(fakeRm + ".real"); err != nil {
		t.Fatal("install: 无备份 rm.real")
	}
	if _, err := os.Stat(filepath.Join(installBinDir, "rmguard")); err != nil {
		t.Fatal("install: rmguard 未装到固定位置")
	}

	cmdUninstall()
	b, _ = os.ReadFile(fakeRm)
	if strings.Contains(string(b), wrapperMarker) {
		t.Fatal("uninstall: 还是包装")
	}
	if _, err := os.Stat(fakeRm + ".real"); err == nil {
		t.Fatal("uninstall: rm.real 残留")
	}
	if _, err := os.Stat(filepath.Join(installBinDir, "rmguard")); err == nil {
		t.Fatal("uninstall: rmguard 残留")
	}
}

func TestInstallAlreadyInstalled(t *testing.T) {
	fakeRm, restore := withFakeRm(t)
	defer restore()
	cmdInstall() // 第一次
	// 第二次: 检测到 .real 存在
	got := captureFatal(t, func() { cmdInstall() })
	_ = got // 不 panic（只是打印提示，return）
	// 包装仍在
	b, _ := os.ReadFile(fakeRm)
	if !strings.Contains(string(b), wrapperMarker) {
		t.Fatal("already-installed 分支误删包装")
	}
}

func TestUninstallNotWrapper(t *testing.T) {
	_, restore := withFakeRm(t)
	defer restore()
	// 未安装时卸载 → 跳过（幂等，不 fatal）
	got := captureFatal(t, func() { cmdUninstall() })
	if got != nil {
		t.Fatal("uninstall 未安装应跳过（幂等），不 fatal")
	}
}

func TestUninstallBackupLost(t *testing.T) {
	fakeRm, restore := withFakeRm(t)
	defer restore()
	cmdInstall()
	os.Remove(fakeRm + ".real") // 模拟备份丢失
	got := captureFatal(t, func() { cmdUninstall() })
	if got == nil {
		t.Fatal("备份丢失应 fatal")
	}
}

func TestFindRmPath(t *testing.T) {
	fakeRm, restore := withFakeRm(t)
	defer restore()
	// 未安装 → fakeRm
	p, err := findRmPath()
	if err != nil || p != fakeRm {
		t.Fatalf("findRmPath (未安装) = %q, err=%v", p, err)
	}
	// 安装后 → fakeRm.real
	cmdInstall()
	p, err = findRmPath()
	if err != nil || p != fakeRm+".real" {
		t.Fatalf("findRmPath (已安装) = %q, err=%v", p, err)
	}
	// 找不到
	rmPaths = []string{filepath.Join(t.TempDir(), "no-such-rm")}
	if _, err := findRmPath(); err == nil {
		t.Fatal("找不到 rm 应报错")
	}
	rmPaths = []string{fakeRm}
}

func TestRealRmArgv(t *testing.T) {
	// 普通 rm
	if argv := realRmArgv("/usr/bin/rm.real", []string{"-rf", "/x"}); argv[0] != "/usr/bin/rm.real" || argv[1] != "-rf" {
		t.Fatalf("normal argv = %v", argv)
	}
	// busybox 符号链接
	home := setupEnv(t)
	bb := filepath.Join(home, "busybox-link")
	os.Symlink("/bin/busybox", bb)
	if argv := realRmArgv(bb, []string{"-rf"}); argv[0] != "/bin/busybox" || argv[1] != "rm" || argv[2] != "-rf" {
		t.Fatalf("busybox argv = %v", argv)
	}
}

func TestCmdStatusInstallStates(t *testing.T) {
	fakeRm, restore := withFakeRm(t)
	defer restore()
	// 状态1: 未劫持(原样, 无备份)
	cmdStatusInstall()
	// 状态2: 劫持 + 备份
	cmdInstall()
	cmdStatusInstall()
	// 状态3: 包装被覆盖(标记没了, 备份在)
	os.WriteFile(fakeRm, []byte("coreutils rm"), 0o755)
	cmdStatusInstall()
	// 状态4: rm 不存在
	rmPaths = []string{filepath.Join(t.TempDir(), "gone")}
	cmdStatusInstall()
}

func TestRunDispatch(t *testing.T) {
	setupEnv(t)
	if code := run([]string{"config", "policy=move"}); code != 0 {
		t.Fatalf("config 返回 %d", code)
	}
	if code := run([]string{"help"}); code != 0 {
		t.Fatalf("help 返回 %d", code)
	}
	if code := run([]string{"bogus"}); code != 1 {
		t.Fatalf("未知命令应返回 1, got %d", code)
	}
	if code := run(nil); code != 1 {
		t.Fatalf("无命令应返回 1, got %d", code)
	}
}
