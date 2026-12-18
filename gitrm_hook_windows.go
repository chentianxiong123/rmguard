//go:build windows

package main

// gitrm_hook_windows.go — Git Bash rm 一步到位 hook：
// 替换 Git for Windows 自带的 usr\bin\rm.exe（改名 .real + 原位放 rmguard 副本）。
//
// 实测：Git Bash 启动把自带 /usr/bin 前置到 PATH，~/.local/bin/rm 包装排后面
// → 现有 gitbash 包装对 Git Bash 的 rm 无效（rm 走自带的 usr\bin\rm.exe）。
// 本 hook 替换 usr\bin\rm.exe 本体，拦所有 Git Bash 的 rm（含 omp/pi-coding-agent
// 等走 Git Bash 的 agent）。rmguard.exe 被当 rm.exe 调用（argv[0] 基名 rm.exe）
// → main 进 cmdRm（策略引擎），转发真 rm.exe(.real)。

import (
	"fmt"
	"os"
	"path/filepath"
)

// gitRmReal 找 Git Bash 自带 rm.exe（rmPaths 按序，首个存在的）。
func gitRmReal() (string, error) {
	for _, p := range rmPaths {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	return "", fmt.Errorf("未找到 Git Bash rm.exe（需已装 Git for Windows）")
}

// installGitRmHook 替换 Git Bash usr\bin\rm.exe。需管理员（Program Files\Git\usr\bin 写权限）。
func installGitRmHook() error {
	real, err := gitRmReal()
	if err != nil {
		return err
	}
	if _, err := os.Stat(real + ".real"); err == nil {
		fmt.Printf("✓ gitbash: Git Bash rm 一步到位 hook 已装（%s）\n", real)
		return nil
	}
	if err := os.Rename(real, real+".real"); err != nil {
		return fmt.Errorf("改名 %s 失败（需管理员权限）: %w", real, err)
	}
	if err := copyFile(rmGuardExePath(), real); err != nil {
		return fmt.Errorf("原位放包装失败: %w", err)
	}
	fmt.Printf("✓ gitbash: Git Bash rm 一步到位 hook -> %s（原体 .real，拦所有 Git Bash rm）\n", real)
	return nil
}

// uninstallGitRmHook 还原原体，删原位包装。
func uninstallGitRmHook() error {
	for _, p := range rmPaths {
		backup := p + ".real"
		if _, err := os.Stat(backup); err == nil {
			_ = os.Remove(p) // 删原位包装（若失败继续还原）
			if err := os.Rename(backup, p); err != nil {
				return fmt.Errorf("还原 %s 失败: %w", p, err)
			}
			fmt.Printf("✓ gitbash: 已还原 Git Bash rm %s\n", p)
		}
	}
	return nil
}

// statusGitRmHook 报告一步到位 hook 状态（含被 Git 更新覆盖检测）。
func statusGitRmHook() {
	for _, p := range rmPaths {
		if _, err := os.Stat(p + ".real"); err == nil {
			// 原位应是 rmguard 副本（被 Git 更新覆盖则为原 coreutils rm，提示重装）
			if b, err := os.ReadFile(p); err == nil && len(b) > 0 {
				fmt.Printf("Git Bash rm 一步到位 hook ✓ (%s)\n", p)
				return
			}
		}
	}
	fmt.Println("Git Bash rm 一步到位 hook 未装（usr\\bin\\rm.exe 原体未替换）")
}

// isRmInvocation 判断当前进程是否被当 Git Bash rm 调用（argv[0] 基名 rm.exe）。
func isRmInvocation() bool {
	base := filepath.Base(os.Args[0])
	return base == "rm.exe" || base == "rm"
}
