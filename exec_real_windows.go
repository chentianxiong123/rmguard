//go:build windows

package main

// exec_real_windows.go — Windows 系 execRealRm：os/exec 启动原 rm.exe。
// syscall.Exec 在 Windows 只是 stub（返回 EWINDOWS），必须用 os/exec 启动真 rm 并传播退出码。

import (
	"os"
	"os/exec"
)

// syscallExec 是 Unix 专属（exec_real_unix.go）；Windows 的 execRealRm 用 os/exec。
// 这里给 stub 让 coverage_test.go（注入 syscallExec）在 Windows 也能编译。
var syscallExec = func(argv0 string, argv []string, env []string) error {
	return os.ErrInvalid
}

// execRealRm 透传给原 rm 真删（Windows: 启动原 rm.exe，继承 stdio，传播退出码）。
func execRealRm(args []string) {
	real, err := findRmPath()
	if err != nil {
		fatal(err)
	}
	cmd := exec.Command(real, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			// 传播真 rm 的退出码（非0退出）
			os.Exit(ee.ExitCode())
		}
		fatal(err)
	}
}
