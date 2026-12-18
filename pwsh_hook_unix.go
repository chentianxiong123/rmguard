//go:build !windows

package main

// pwsh_hook_unix.go — 非 Windows：无 PowerShell 一步到位 hook。

func isPwshInvocation() bool { return false }

func cmdPwsh(args []string) int { return 1 }
