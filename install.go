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
	if link, err := os.Readlink(real); err == nil {
		switch {
		case strings.Contains(link, "busybox"):
			return append([]string{"/bin/busybox", "rm"}, args...)
		case strings.Contains(link, "coreutils"):
			// Termux coreutils 多调用：改名 rm.real 后 argv[0]=rm.real 认不了 applet，
			// 显式用 $PREFIX/bin/coreutils rm（argv[0]=rm）转发。
			return append([]string{filepath.Join(filepath.Dir(real), "coreutils"), "rm"}, args...)
		}
	}
	return append([]string{real}, args...)
}

// executableFn 是可注入的 os.Executable（测试可模拟错误）。
var executableFn = os.Executable

// writeFileFn 是可注入的 os.WriteFile（测试可模拟写包装失败）。
var writeFileFn = os.WriteFile

// rmGuardBinPath 是安装后 rmguard 二进制的固定位置。
func rmGuardBinPath() string {
	return filepath.Join(installBinDir, "rmguard")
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
