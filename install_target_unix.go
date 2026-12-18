//go:build !windows

package main

// install_target_unix.go — Unix 系：劫持系统 rm（改名备份 + 薄壳包装）。
// Windows 专属目标（gitbash/powershell/python）在此为"仅 Windows"错误桩。

import (
	"fmt"
	"os"
	"strings"
)

// renameFn 是可注入的 os.Rename（测试可模拟还原改名失败）。
var renameFn = os.Rename

// installTargetRm 劫持系统 rm（Unix）。
func installTargetRm() error {
	rmPath := rmLocation()
	if rmPath == "" {
		fatalNoRm()
	}
	realPath := rmPath + ".real"
	// 防重复安装
	if _, err := os.Stat(realPath); err == nil {
		fmt.Printf("已检测到 %s 存在，可能已安装。先卸载再装。\n", realPath)
		return nil
	}
	// 校验当前 rm 是原二进制（非我们的包装）
	if b, err := os.ReadFile(rmPath); err == nil && strings.Contains(string(b), wrapperMarker) {
		fmt.Printf("%s 已是 rmguard 包装\n", rmPath)
		return nil
	}
	// 1) 只改名备份
	if err := os.Rename(rmPath, realPath); err != nil {
		return fmt.Errorf("改名备份失败: %w", err)
	}
	fmt.Printf("✓ 已改名备份: %s -> %s (原 rm 完好)\n", rmPath, realPath)

	// 2) 复制自身到固定位置
	self, err := executableFn()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(installBinDir, 0o755); err != nil {
		return err
	}
	if err := copyFile(self, rmGuardBinPath()); err != nil {
		return fmt.Errorf("复制 rmguard 失败: %w", err)
	}
	os.Chmod(rmGuardBinPath(), 0o755)
	fmt.Printf("✓ 已装 rmguard 到 %s\n", rmGuardBinPath())

	// 3) 写包装（薄壳）
	script := strings.ReplaceAll(wrapperScript, "%RMGUARD%", rmGuardBinPath())
	if err := writeFileFn(rmPath, []byte(script), 0o755); err != nil {
		// 回滚
		os.Rename(realPath, rmPath)
		return fmt.Errorf("写包装失败(已回滚): %w", err)
	}
	fmt.Printf("✓ 已装包装: %s (rm 现走 rmguard)\n", rmPath)
	fmt.Printf("  策略(配置文件 policy): move=移到桶 | passthrough=真删透传 | centralized=中心化跨区\n")
	fmt.Printf("  卸载还原: rmguard uninstall\n")
	return nil
}

// uninstallTargetRm 卸载并还原原 rm（Unix）。
func uninstallTargetRm() error {
	rmPath := rmLocation()
	if rmPath == "" {
		fatalNoRm()
	}
	realPath := rmPath + ".real"
	// 校验当前 rm 是我们的包装
	b, err := os.ReadFile(rmPath)
	if err != nil || !strings.Contains(string(b), wrapperMarker) {
		fmt.Printf("rm 未安装/非 rmguard 包装，跳过（不误删原 rm）\n")
		return nil
	}
	if _, err := os.Stat(realPath); err != nil {
		return fmt.Errorf("%s 不存在，原 rm 备份丢失？", realPath)
	}
	// 1) 删包装（只删包装，不删 rm.real）
	if err := os.Remove(rmPath); err != nil {
		return err
	}
	// 2) 改名还原
	if err := renameFn(realPath, rmPath); err != nil {
		return fmt.Errorf("还原失败: %w", err)
	}
	fmt.Printf("✓ 已还原 %s (原 rm 逐字节回来)\n", rmPath)
	os.Remove(rmGuardBinPath())
	return nil
}

// statusRm 显示 rm 劫持状态（Unix）。
func statusRm() {
	wrapper := rmLocation()
	if wrapper == "" {
		fmt.Println("rm: 未找到")
		return
	}
	realPath := wrapper + ".real"
	backupOK := false
	if st, err := os.Stat(realPath); err == nil {
		backupOK = st.Size() > 0
	}
	if b, err := os.ReadFile(wrapper); err == nil && strings.Contains(string(b), wrapperMarker) {
		fmt.Printf("rm 已劫持 ✓ (%s) | 原 rm 备份 %s %s\n", wrapper, realPath, map[bool]string{true: "✓", false: "✗"}[backupOK])
		return
	}
	// 包装标记没了但备份在 → coreutils 升级覆盖了包装
	if backupOK {
		fmt.Printf("⚠ %s 不是 rmguard 包装，但 %s 备份还在 → 包装可能被 coreutils 升级覆盖\n", wrapper, realPath)
		fmt.Printf("  建议: rmguard uninstall && rmguard install (重装), 或手动检查\n")
		return
	}
	fmt.Printf("rm 未劫持（%s 是原样）\n", wrapper)
}

// Windows 专属目标在 Unix 上的错误桩。
func installTargetGitBash() error    { return fmt.Errorf("目标 gitbash 仅支持 Windows") }
func uninstallTargetGitBash() error  { return fmt.Errorf("目标 gitbash 仅支持 Windows") }
func statusGitBash()                 { fmt.Println("gitbash: 仅支持 Windows") }
func installTargetPowerShell() error { return fmt.Errorf("目标 powershell 仅支持 Windows") }
func uninstallTargetPowerShell() error {
	return fmt.Errorf("目标 powershell 仅支持 Windows")
}
func statusPowerShell()            { fmt.Println("powershell: 仅支持 Windows") }
func installTargetPython() error   { return fmt.Errorf("目标 python 仅支持 Windows") }
func uninstallTargetPython() error { return fmt.Errorf("目标 python 仅支持 Windows") }
func statusPython()                { fmt.Println("python: 仅支持 Windows") }
