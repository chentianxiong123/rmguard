//go:build windows

package main

// step_hook_windows.go — 一步到位 hook 共享原语。
// 替换本体 = 改名 <name>.real + 原位放 rmguard 副本（拦截后转发 .real）。
// gitrm（usr\bin\rm.exe）与 pwsh（pwsh.exe/powershell.exe）共用，避免重复。
//
// 用户定调（2026-12-19）：以后全走这种 hook（替换本体、改名 .real + 原位包装），
// 要管理员就申请。Git for Windows / PS7 更新会覆盖原位副本（.real 残留）——
// status 检测，被覆盖后重跑 install --target ... 重装。

import (
	"fmt"
	"os"
)

// stepHookInstall 替换本体：改名 .real + 原位放 rmguard 副本。需管理员。
func stepHookInstall(real string) error {
	if stepHookInstalled(real) {
		return nil // 已装
	}
	if err := os.Rename(real, real+".real"); err != nil {
		return fmt.Errorf("改名 %s 失败（需管理员权限）: %w", real, err)
	}
	if err := copyFile(rmGuardExePath(), real); err != nil {
		return fmt.Errorf("原位放包装失败: %w", err)
	}
	return nil
}

// stepHookUninstall 还原 .real（删原位包装 + 改名回原体）。返回是否还原了。
func stepHookUninstall(real string) (bool, error) {
	backup := real + ".real"
	if _, err := os.Stat(backup); err != nil {
		return false, nil // 未装
	}
	_ = os.Remove(real) // 删原位包装（若失败继续还原）
	if err := os.Rename(backup, real); err != nil {
		return true, fmt.Errorf("还原 %s 失败: %w", real, err)
	}
	return true, nil
}

// stepHookInstalled 检测 .real 是否存在（已装）。
func stepHookInstalled(real string) bool {
	_, err := os.Stat(real + ".real")
	return err == nil
}
