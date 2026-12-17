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
	"os/exec"
	"path/filepath"
	"strings"
)

const wrapperMarker = "# rmguard-wrapper"

// wrapperScript 是放到 rm 位置的包装。
const wrapperScript = `#!/bin/sh
# rmguard-wrapper
REAL=%REAL%
if [ "${RMGUARD_REAL:-0}" = "1" ]; then
  # busybox: 改名后符号链接按调用名找 applet 会失败，需带 applet 名
  if [ -L "$REAL" ] && [ "$(readlink "$REAL")" = "/bin/busybox" ]; then
    exec /bin/busybox rm "$@"
  fi
  exec "$REAL" "$@"
fi
exec %RMGUARD% put "$@"
`

// findRmPath 定位真实 rm 入口。
func findRmPath() (string, error) {
	// 优先 /usr/bin/rm（coreutils 独立二进制）
	if st, err := os.Stat("/usr/bin/rm"); err == nil && !st.IsDir() {
		if link, err := os.Readlink("/usr/bin/rm"); err != nil || !strings.Contains(link, "busybox") {
			return "/usr/bin/rm", nil
		}
	}
	if _, err := os.Stat("/bin/rm"); err == nil {
		return "/bin/rm", nil
	}
	return "", fmt.Errorf("找不到 rm")
}

// rmGuardBinPath 是安装后 rmguard 二进制的固定位置。
func rmGuardBinPath() string {
	return "/usr/local/bin/rmguard"
}

// cmdInstall 劫持 rm。
func cmdInstall() {
	rmPath, err := findRmPath()
	if err != nil {
		fatal(err)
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
	self, err := os.Executable()
	if err != nil {
		fatal(err)
	}
	os.MkdirAll("/usr/local/bin", 0o755)
	if err := copyFile(self, rmGuardBinPath()); err != nil {
		fatal(fmt.Errorf("复制 rmguard 失败: %w", err))
	}
	os.Chmod(rmGuardBinPath(), 0o755)
	fmt.Printf("✓ 已装 rmguard 到 %s\n", rmGuardBinPath())

	// 3) 写包装
	script := strings.ReplaceAll(wrapperScript, "%REAL%", realPath)
	script = strings.ReplaceAll(script, "%RMGUARD%", rmGuardBinPath())
	if err := os.WriteFile(rmPath, []byte(script), 0o755); err != nil {
		// 回滚
		os.Rename(realPath, rmPath)
		fatal(fmt.Errorf("写包装失败(已回滚): %w", err))
	}
	fmt.Printf("✓ 已装包装: %s (rm 现走 rmguard)\n", rmPath)
	fmt.Printf("  真删入口: RMGUARD_REAL=1 rm ... 或 rmguard purge\n")
	fmt.Printf("  卸载还原: rmguard uninstall\n")
}

// cmdUninstall 卸载并还原原 rm（逐字节）。
func cmdUninstall() {
	rmPath, err := findRmPath()
	if err != nil {
		fatal(err)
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
	if err := os.Rename(realPath, rmPath); err != nil {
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

// cmdStatusInstall 显示安装状态。
func cmdStatusInstall() {
	rmPath, err := findRmPath()
	if err != nil {
		fmt.Println("rm: 未找到")
		return
	}
	realPath := rmPath + ".real"
	if b, err := os.ReadFile(rmPath); err == nil && strings.Contains(string(b), wrapperMarker) {
		backupOK := false
		if st, err := os.Stat(realPath); err == nil {
			backupOK = st.Size() > 0
		}
		fmt.Printf("rm 已劫持 ✓ (%s) | 原 rm 备份 %s %s\n", rmPath, realPath, map[bool]string{true: "✓", false: "✗"}[backupOK])
		return
	}
	fmt.Printf("rm 未劫持（%s 是原样）\n", rmPath)
}

var _ = exec.Command // 保留 import
var _ = filepath.Join
