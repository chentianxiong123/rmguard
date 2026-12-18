//go:build windows

package main

// rmpath_windows.go — Windows 的可劫持 rm 位置。
//
// 原生 Windows 没有 rm；agent 在 Windows 上执行 POSIX 命令走 Git Bash（Git for Windows），
// 其 rm 位于 Git 安装目录的 usr\bin。rmguard 的 rm 包装（放 .local\bin，Git Bash PATH 首位）
// 转发到这里。用户的 busybox/自装工具不在此列（不是 agent 默认用的）。
//
// 若装了多个 Git（Scoop/winget/便携），可往 rmPaths 追加候选路径，按序探测。

import (
	"os"
	"path/filepath"
)

// rmPaths 按序探测的 rm 候选（Git Bash 的 rm.exe）。
var rmPaths = []string{
	`C:\Program Files\Git\usr\bin\rm.exe`,
	`C:\Program Files\Git\bin\rm.exe`,
}

// installBinDir 是 rmguard 自身二进式的固定安装目录。
// Windows: 用户 ~/.local/bin —— Git Bash PATH 第一位，rm 包装也放这。
var installBinDir = func() string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".local", "bin")
	}
	return `C:\Users\a1\.local\bin`
}()
