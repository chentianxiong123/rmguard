package main

// targets.go — 拦截目标选择（--target gitbash,powershell,python | rm）
// 让用户决定对谁下手：Git Bash rm / PowerShell Remove-Item / Python 删除 API。
// 分发到平台实现：install_target_unix.go（rm）或 install_target_windows.go（gitbash/powershell/python）。

import (
	"fmt"
	"os"
	"runtime"
	"strings"
)

// validTargets 是所有支持的目标。
var validTargets = []string{"rm", "gitbash", "powershell", "python"}

// isWindowsRuntime 判断是否 Windows 运行时（测试可覆盖）。
var isWindowsRuntime = func() bool { return runtime.GOOS == "windows" }

// platformDefaultTargets 返回平台默认目标。
func platformDefaultTargets() []string {
	if isWindowsRuntime() {
		return []string{"gitbash", "powershell", "python"}
	}
	return []string{"rm"}
}

// parseTargets 解析逗号分隔目标串（校验合法）。
func parseTargets(s string) ([]string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	var out []string
	seen := map[string]bool{}
	for _, t := range strings.Split(s, ",") {
		t = strings.ToLower(strings.TrimSpace(t))
		if t == "" {
			continue
		}
		if !validTarget(t) {
			return nil, fmt.Errorf("未知目标: %q (可用: %s)", t, strings.Join(validTargets, ", "))
		}
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out, nil
}

// validTarget 判断目标是否合法。
func validTarget(t string) bool {
	for _, v := range validTargets {
		if v == t {
			return true
		}
	}
	return false
}

// stripTargets 从参数里提取 --target x,y,z，返回 (目标, 剩余参数)。
func stripTargets(args []string) ([]string, []string) {
	var targets []string
	var rest []string
	i := 0
	for i < len(args) {
		if args[i] == "--target" && i+1 < len(args) {
			t, err := parseTargets(args[i+1])
			if err != nil {
				fatal(err)
			}
			targets = t
			i += 2 // 跳过 --target 及其值
			continue
		}
		rest = append(rest, args[i])
		i++
	}
	return targets, rest
}

// resolveTargets 返回生效目标（--target 显式 → config.targets → 平台默认）。
// config.targets 非法时警告并回落平台默认（不静默）。
func resolveTargets(explicit []string, cfgTargets string) []string {
	if len(explicit) > 0 {
		return explicit
	}
	if cfgTargets != "" {
		if t, err := parseTargets(cfgTargets); err == nil && len(t) > 0 {
			return t
		} else {
			fmt.Fprintf(os.Stderr, "⚠ config targets=%q 无效，回落平台默认: %s\n",
				cfgTargets, strings.Join(platformDefaultTargets(), ","))
		}
	}
	return platformDefaultTargets()
}

// installTarget 安装单个目标（分发到平台实现）。
func installTarget(t string) error {
	switch t {
	case "rm":
		return installTargetRm()
	case "gitbash":
		return installTargetGitBash()
	case "powershell":
		return installTargetPowerShell()
	case "python":
		return installTargetPython()
	}
	return fmt.Errorf("未知目标: %s", t)
}

// uninstallTarget 卸载单个目标。
func uninstallTarget(t string) error {
	switch t {
	case "rm":
		return uninstallTargetRm()
	case "gitbash":
		return uninstallTargetGitBash()
	case "powershell":
		return uninstallTargetPowerShell()
	case "python":
		return uninstallTargetPython()
	}
	return fmt.Errorf("未知目标: %s", t)
}

// statusTarget 显示单个目标状态。
func statusTarget(t string) {
	switch t {
	case "rm":
		statusRm()
	case "gitbash":
		statusGitBash()
	case "powershell":
		statusPowerShell()
	case "python":
		statusPython()
	}
}

// installTargetsOverride 是 --target 的显式覆盖（空=用配置/平台默认）。
var installTargetsOverride []string

// cmdInstall 按目标安装劫持（共享入口；分发到平台实现）。
func cmdInstall() {
	cfg, _ := loadConfig()
	targets := resolveTargets(installTargetsOverride, cfg.Targets)
	if len(targets) == 0 {
		fatal("没有要安装的目标")
	}
	fmt.Printf("目标: %s\n", strings.Join(targets, ", "))
	fail := 0
	for _, t := range targets {
		if err := installTarget(t); err != nil {
			fmt.Fprintf(os.Stderr, "✗ [%s] %v\n", t, err)
			fail++
		}
	}
	if fail > 0 {
		fatal(fmt.Sprintf("%d 个目标安装失败", fail))
	}
}

// cmdUninstall 按目标卸载（共享入口）。
func cmdUninstall() {
	cfg, _ := loadConfig()
	targets := resolveTargets(installTargetsOverride, cfg.Targets)
	if len(targets) == 0 {
		fatal("没有要卸载的目标")
	}
	fmt.Printf("目标: %s\n", strings.Join(targets, ", "))
	var errs []string
	for _, t := range targets {
		if err := uninstallTarget(t); err != nil {
			errs = append(errs, fmt.Sprintf("[%s] %v", t, err))
		}
	}
	if len(errs) > 0 {
		fatal(strings.Join(errs, "\n"))
	}
}

// cmdStatusInstall 显示各目标安装状态（共享入口）。
func cmdStatusInstall() {
	cfg, _ := loadConfig()
	targets := resolveTargets(installTargetsOverride, cfg.Targets)
	for _, t := range targets {
		statusTarget(t)
	}
}
