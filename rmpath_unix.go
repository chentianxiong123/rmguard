//go:build !windows

package main

// rmpath_unix.go — Unix 系（Linux/macOS/BSD）的 rm 位置。
// 两个都探：优先已存在的那个（rmLocation 按序 stat）。

var rmPaths = []string{"/usr/bin/rm", "/bin/rm"}

// installBinDir 是 rmguard 自身二进制的固定安装目录。
var installBinDir = "/usr/local/bin"
