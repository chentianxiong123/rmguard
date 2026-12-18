//go:build !windows

package main

// rm_invoke_unix.go — 非 Windows：无 Git Bash rm 一步到位 hook（Unix 用 rmguard rm 显式）。

func isRmInvocation() bool { return false }
