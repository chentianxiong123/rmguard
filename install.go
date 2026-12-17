package main

// install.go — 劫持 rm：改名备份(只改名不删除) + 装包装 + 卸载还原
//
// 无损害还原原则（用户强调）：
//   - 原 rm 只 mv 成 <rm>.real（原子、可逆），永不删除。
//   - 真删走 <rm>.real（原二进制），包装自己不实现删除。
//   - uninstall: 删包装 + mv <rm>.real 回原位，逐字节还原。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// rmPaths / installBinDir 由平台文件声明（build tag 分流）：
//   - rmpath_unix.go   (非 Windows): /usr/bin/rm,/bin/rm + /usr/local/bin
//   - rmpath_windows.go(Windows)   : 无 rm 可劫持（空）
// 测试可覆盖（withFakeRm 指向临时假 rm）。

const wrapperMarker = "# rmguard-wrapper"

// wrapperScript 是放到 rm 位置的包装（薄壳：只转发给 rmguard rm，策略全在 Go 里）。
const wrapperScript = `#!/bin/sh
# rmguard-wrapper
exec %RMGUARD% rm "$@"
`

// rmLocation 返回 rm 所在位置（包装/原样 rm 的路径，不含 .real）。
func rmLocation() string {
	for _, p := range rmPaths {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

// fatalNoRm 按平台给出清晰的"无 rm 可劫持"错误。
func fatalNoRm() {
	if len(rmPaths) == 0 {
		fatal("此平台没有可劫持的 rm（Windows 无 rm；请用 rmguard put 手动进桶）")
	}
	fatal("找不到 rm 位置（请确认已安装 coreutils/binutils，且 /bin/rm 或 /usr/bin/rm 存在）")
}

// findRmPath 定位真实 rm 入口。已安装时用备份 rm.real；未安装用原样 rm。
func findRmPath() (string, error) {
	// 已安装：用备份（原 rm 改名而来）
	for _, p := range rmPaths {
		if st, err := os.Stat(p + ".real"); err == nil && !st.IsDir() {
			return p + ".real", nil
		}
	}
	// 未安装：原样 rm（跳过 busybox 符号链接，让 /bin/rm 兜底）
	for _, p := range rmPaths {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			if link, err := os.Readlink(p); err != nil || !strings.Contains(link, "busybox") {
				return p, nil
			}
		}
	}
	for _, p := range rmPaths {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("找不到 rm")
}

// realRmArgv 构造真实 rm 的 argv（busybox 按调用名找 applet，需带 applet 名）。
func realRmArgv(real string, args []string) []string {
	if link, err := os.Readlink(real); err == nil && strings.Contains(link, "busybox") {
		return append([]string{"/bin/busybox", "rm"}, args...)
	}
	return append([]string{real}, args...)
}

// executableFn 是可注入的 os.Executable（测试可模拟错误）。
var executableFn = os.Executable

// writeFileFn 是可注入的 os.WriteFile（测试可模拟写包装失败）。
var writeFileFn = os.WriteFile

// syscallExec 是可覆盖的 syscall.Exec（测试可捕获 argv 而不替换进程）。
var syscallExec = syscall.Exec

// execRealRm 透传给原 rm 真删。
func execRealRm(args []string) {
	real, err := findRmPath()
	if err != nil {
		fatal(err)
	}
	argv := realRmArgv(real, args)
	if err := syscallExec(argv[0], argv, os.Environ()); err != nil {
		fatal(err)
	}
}

// rmGuardBinPath 是安装后 rmguard 二进制的固定位置。
func rmGuardBinPath() string {
	return filepath.Join(installBinDir, "rmguard")
}

// cmdInstall 劫持 rm。
func cmdInstall() {
	rmPath := rmLocation()
	if rmPath == "" {
		fatalNoRm()
	}
	realPath := rmPath + ".real"
	// 防重复安装
	if _, err := os.Stat(realPath); err == nil {
		fmt.Printf("已检测到 %s 存在，可能已安装。先卸载再装。\n", realPath)
		return
	}
	// 校验当前 rm 是原二进制（非我们的包装）
	if b, err := os.ReadFile(rmPath); err == nil && strings.Contains(string(b), wrapperMarker) {
		fmt.Printf("%s 已是 rmguard 包装\n", rmPath)
		return
	}
	// 1) 只改名备份
	if err := os.Rename(rmPath, realPath); err != nil {
		fatal(fmt.Errorf("改名备份失败: %w", err))
	}
	fmt.Printf("✓ 已改名备份: %s -> %s (原 rm 完好)\n", rmPath, realPath)

	// 2) 复制自身到固定位置
	self, err := executableFn()
	if err != nil {
		fatal(err)
	}
	os.MkdirAll(installBinDir, 0o755)
	if err := copyFile(self, rmGuardBinPath()); err != nil {
		fatal(fmt.Errorf("复制 rmguard 失败: %w", err))
	}
	os.Chmod(rmGuardBinPath(), 0o755)
	fmt.Printf("✓ 已装 rmguard 到 %s\n", rmGuardBinPath())

	// 3) 写包装（薄壳）
	script := strings.ReplaceAll(wrapperScript, "%RMGUARD%", rmGuardBinPath())
	if err := writeFileFn(rmPath, []byte(script), 0o755); err != nil {
		// 回滚
		os.Rename(realPath, rmPath)
		fatal(fmt.Errorf("写包装失败(已回滚): %w", err))
	}
	fmt.Printf("✓ 已装包装: %s (rm 现走 rmguard)\n", rmPath)
	fmt.Printf("  策略(配置文件 policy): move=移到桶 | passthrough=真删透传 | centralized=中心化跨区\n")
	fmt.Printf("  卸载还原: rmguard uninstall\n")
}

// renameFn 是可注入的 os.Rename（测试可模拟还原改名失败）。
var renameFn = os.Rename

// cmdUninstall 卸载并还原原 rm（逐字节）。
func cmdUninstall() {
	rmPath := rmLocation()
	if rmPath == "" {
		fatalNoRm()
	}
	realPath := rmPath + ".real"
	// 校验当前 rm 是我们的包装
	b, err := os.ReadFile(rmPath)
	if err != nil || !strings.Contains(string(b), wrapperMarker) {
		fatal(fmt.Errorf("%s 不是 rmguard 包装，不还原（防误删原 rm）", rmPath))
	}
	if _, err := os.Stat(realPath); err != nil {
		fatal(fmt.Errorf("%s 不存在，原 rm 备份丢失？", realPath))
	}
	// 1) 删包装（只删包装，不删 rm.real）
	if err := os.Remove(rmPath); err != nil {
		fatal(err)
	}
	// 2) 改名还原
	if err := renameFn(realPath, rmPath); err != nil {
		fatal(fmt.Errorf("还原失败: %w", err))
	}
	fmt.Printf("✓ 已还原 %s (原 rm 逐字节回来)\n", rmPath)
	os.Remove(rmGuardBinPath())
}

// copyFile 复制文件（不删源）。
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := ioCopy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// cmdStatusInstall 显示安装状态（含包装被 coreutils 升级覆盖检测）。
func cmdStatusInstall() {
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
