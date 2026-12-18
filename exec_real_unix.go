//go:build !windows

package main

// exec_real_unix.go — Unix 系 execRealRm：syscall.Exec 替换进程（真删透传）。

import (
	"os"
	"syscall"
)

// syscallExec 是可覆盖的 syscall.Exec（测试可捕获 argv 而不替换进程）。
var syscallExec = syscall.Exec

// execRealRm 透传给原 rm 真删（Unix: exec 替换进程，保留退出码）。
func execRealRm(args []string) {
	real, err := findRmPath()
	if err != nil {
		fatal(err)
	}
	argv := realRmArgv(real, args)
	if err := syscallExec(argv[0], argv, os.Environ()); err != nil {
		fatal(err)
	}
}
