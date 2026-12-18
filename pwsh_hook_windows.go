//go:build windows

package main

// pwsh_hook_windows.go — PowerShell 一步到位 hook：
// 替换 pwsh.exe/powershell.exe 本体（改名 .real + 原位放 rmguard 副本），
// 拦截所有 PowerShell 调用——含 DSH 用的 `pwshPath -NoProfile`（绝对路径，$PROFILE 覆写无效）。
//
// 原体改名 <name>.real；原位副本 = rmguard.exe（argv[0] 基名为 pwsh.exe/powershell.exe →
// cmdPwsh：点源独立 hook 文件 → 转发真 pwsh.exe(.real)）。

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// pwshHookFile 是独立 hook 文件（Remove-Item 覆写，调真 rmguard.exe）。
func pwshHookFile() string {
	return filepath.Join(installBinDir, "rmguard-pshook.ps1")
}

// pwshCandidates 是真 pwsh.exe 候选位置（PS7 优先，5.1 兜底）。
func pwshCandidates() []string {
	pf := os.Getenv("ProgramFiles")
	if pf == "" {
		pf = `C:\Program Files`
	}
	sr := os.Getenv("SystemRoot")
	if sr == "" {
		sr = `C:\Windows`
	}
	return []string{
		filepath.Join(pf, "PowerShell", "7", "pwsh.exe"),
		filepath.Join(sr, "System32", "WindowsPowerShell", "v1.0", "powershell.exe"),
	}
}

// findPwshReal 找第一个存在的 pwsh.exe（原体）。
func findPwshReal() (string, error) {
	for _, p := range pwshCandidates() {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("未找到 pwsh.exe/powershell.exe（需已装 PS7 或系统自带 5.1）")
}

// installPwshHook 替换 pwsh.exe 本体。需管理员（Program Files\PowerShell\7 写权限）。
func installPwshHook() error {
	real, err := findPwshReal()
	if err != nil {
		return err
	}
	if _, err := os.Stat(real + ".real"); err == nil {
		fmt.Printf("✓ powershell: 一步到位 hook 已装（%s）\n", real)
		return nil
	}
	if err := os.MkdirAll(installBinDir, 0o755); err != nil {
		return err
	}
	hook := strings.ReplaceAll(psHookTemplate, "%RMGUARDEXE%", rmGuardExePath())
	if err := os.WriteFile(pwshHookFile(), []byte(hook), 0o644); err != nil {
		return fmt.Errorf("写 hook 文件失败: %w", err)
	}
	if err := os.Rename(real, real+".real"); err != nil {
		return fmt.Errorf("改名 %s 失败（需管理员权限）: %w", real, err)
	}
	if err := copyFile(rmGuardExePath(), real); err != nil {
		return fmt.Errorf("原位放包装失败: %w", err)
	}
	fmt.Printf("✓ powershell: 一步到位 hook -> %s（原体 .real，拦所有含 -NoProfile 调用）\n", real)
	return nil
}

// uninstallPwshHook 还原原体，删包装与 hook 文件。
func uninstallPwshHook() error {
	for _, p := range pwshCandidates() {
		backup := p + ".real"
		if _, err := os.Stat(backup); err == nil {
			_ = os.Remove(p) // 删原位包装（若失败继续还原）
			if err := os.Rename(backup, p); err != nil {
				return fmt.Errorf("还原 %s 失败: %w", p, err)
			}
			fmt.Printf("✓ powershell: 已还原 %s\n", p)
		}
	}
	_ = os.Remove(pwshHookFile())
	return nil
}

// statusPwshHook 报告一步到位 hook 状态。
func statusPwshHook() {
	for _, p := range pwshCandidates() {
		if _, err := os.Stat(p + ".real"); err == nil {
			fmt.Printf("一步到位 hook ✓ (%s)\n", p)
			return
		}
	}
	fmt.Println("一步到位 hook 未装（pwsh.exe 原体未替换）")
}

// isPwshInvocation 判断当前进程是否被当 pwsh 调用（argv[0] 基名，或带 pwsh 专属参数）。
func isPwshInvocation() bool {
	base := filepath.Base(os.Args[0])
	if base == "pwsh.exe" || base == "powershell.exe" {
		return true
	}
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "-NoLogo", "-NoProfile", "-Command", "-NonInteractive":
			return true
		}
	}
	return false
}

// cmdPwsh 是 rmguard.exe 被当 pwsh 调用时的入口：点源 hook 文件 → 转发真 pwsh.exe(.real)。
func cmdPwsh(args []string) int {
	real := pwshRealPath()
	if real == "" {
		fmt.Fprintln(os.Stderr, "rmguard pwsh: 找不到真 pwsh.exe(.real)")
		return 1
	}
	hook := pwshHookFile()
	if _, err := os.Stat(hook); err != nil {
		fmt.Fprintln(os.Stderr, "rmguard pwsh: 找不到 hook 文件", hook)
		return 1
	}
	cmd, file, enc, keep := parsePwshArgs(args)
	inject := ". '" + hook + "'; "
	final := append([]string{}, keep...)
	switch {
	case enc != "":
		dec := decodeBase64(enc)
		final = append(final, "-EncodedCommand", encodeBase64(inject+dec))
	case cmd != "":
		final = append(final, "-Command", inject+cmd)
	case file != "":
		final = append(final, "-Command", inject+"& '"+file+"'")
	default:
		final = append(final, "-Command", inject+"& { "+strings.Join(args, " ")+" }")
	}
	c := exec.Command(real, final...)
	c.Stdin = os.Stdin
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	if err := c.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode()
		}
		fmt.Fprintln(os.Stderr, "rmguard pwsh: 转发失败:", err)
		return 1
	}
	return 0
}

// pwshRealPath 找当前被当 pwsh 的 exe 对应的 .real 原体。
func pwshRealPath() string {
	if self, err := os.Executable(); err == nil {
		if _, err := os.Stat(self + ".real"); err == nil {
			return self + ".real"
		}
	}
	for _, p := range pwshCandidates() {
		if _, err := os.Stat(p + ".real"); err == nil {
			return p + ".real"
		}
	}
	return ""
}
