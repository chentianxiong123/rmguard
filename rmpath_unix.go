//go:build !windows

package main

// rmpath_unix.go — Unix 系（Linux/macOS/BSD/Termux）的 rm 位置。
// 两个都探：优先已存在的那个（rmLocation 按序 stat）。
// Termux（Android）：rm 在 $PREFIX/bin/rm（PREFIX=/data/data/com.termux/files/usr），
// 无 /usr/bin/rm；检测到 PREFIX 就把 $PREFIX/bin/rm 放最前。

import (
	"os"
	"path/filepath"
)

// rmPaths 按序探测的 rm 候选。
var rmPaths = func() []string {
	paths := []string{"/usr/bin/rm", "/bin/rm"}
	if p := os.Getenv("PREFIX"); p != "" {
		paths = append([]string{filepath.Join(p, "bin", "rm")}, paths...)
	}
	return paths
}()

// installBinDir 是 rmguard 自身二进制的固定安装目录。
// Termux：$PREFIX/bin（用户可写，无 /usr/local/bin）；其他 Unix：/usr/local/bin。
var installBinDir = func() string {
	if p := os.Getenv("PREFIX"); p != "" {
		return filepath.Join(p, "bin")
	}
	return "/usr/local/bin"
}()
