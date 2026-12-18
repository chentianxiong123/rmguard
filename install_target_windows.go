//go:build windows

package main

// install_target_windows.go — Windows 拦截目标：
//   - gitbash:  .local\bin\rm 包装（Git Bash PATH 首位）→ rmguard rm
//   - powershell: $PROFILE 覆写 Remove-Item → rmguard rm
//   - python:    sitecustomize.py 补丁 os.remove/shutil.rmtree/Path.unlink → rmguard rm
//
// 全部可逆：uninstall 移除各自的 hook；rmguard.exe 在无任何 hook 时一并移除。

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// ---- 共享 ----

// windowsHome 返回用户主目录（兜底 C:\Users\a1）。
func windowsHome() string {
	h, err := os.UserHomeDir()
	if err != nil || h == "" {
		return `C:\Users\a1`
	}
	return h
}

// rmGuardExePath 是 rmguard.exe 的固定位置（installBinDir 下）。
func rmGuardExePath() string {
	return filepath.Join(installBinDir, "rmguard.exe")
}

// ensureRmGuardExe 把当前运行二进制放到 installBinDir\rmguard.exe（升级/新装统一）。
// 若运行的已是目标位置（自路径相同），跳过；否则覆盖（升级 hook 调用新版）。
func ensureRmGuardExe() error {
	self, err := executableFn()
	if err != nil {
		return err
	}
	if samePath(self, rmGuardExePath()) {
		return nil
	}
	if err := os.MkdirAll(installBinDir, 0o755); err != nil {
		return err
	}
	return copyFile(self, rmGuardExePath())
}

// samePath 判断两个路径是否指向同一文件（Windows 大小写不敏感 + 归一化）。
func samePath(a, b string) bool {
	ca, cb := filepath.Clean(a), filepath.Clean(b)
	if strings.EqualFold(ca, cb) {
		return true
	}
	// 再比绝对路径（防相对/绝对差异）
	if pa, err := filepath.Abs(ca); err == nil {
		if pb, err := filepath.Abs(cb); err == nil {
			return strings.EqualFold(pa, pb)
		}
	}
	return false
}

// gitBashWrapper 是放到 .local\bin\rm 的包装（Git Bash PATH 首位；rmguard.exe 同目录随 PATH 解析）。
const gitBashWrapper = `#!/bin/sh
# rmguard-wrapper
exec rmguard.exe rm "$@"
`

// ---- Git Bash ----

func installTargetGitBash() error {
	if err := ensureRmGuardExe(); err != nil {
		return err
	}
	w := filepath.Join(installBinDir, "rm")
	if b, err := os.ReadFile(w); err == nil && strings.Contains(string(b), wrapperMarker) {
		fmt.Printf("✓ gitbash 已安装: %s\n", w)
		return nil
	}
	if err := os.WriteFile(w, []byte(gitBashWrapper), 0o755); err != nil {
		return fmt.Errorf("写 gitbash 包装失败: %w", err)
	}
	fmt.Printf("✓ gitbash: rm 包装 -> %s（Git Bash PATH 首位）\n", w)
	fmt.Printf("  rm 现在走 rmguard（策略: move=移桶 | passthrough=透传 | centralized=中心化）\n")
	return installGitRmHook()
}

func uninstallTargetGitBash() error {
	w := filepath.Join(installBinDir, "rm")
	b, err := os.ReadFile(w)
	if err != nil || !strings.Contains(string(b), wrapperMarker) {
		fmt.Printf("gitbash rm 未安装/非 rmguard 包装，跳过\n")
		return nil
	}
	if err := os.Remove(w); err != nil {
		return err
	}
	fmt.Printf("✓ gitbash: 已移除 rm 包装 %s\n", w)
	if err := uninstallGitRmHook(); err != nil {
		return err
	}
	removeRmGuardExe()
	return nil
}

func statusGitBash() {
	w := filepath.Join(installBinDir, "rm")
	profileOK := false
	if b, err := os.ReadFile(w); err == nil && strings.Contains(string(b), wrapperMarker) {
		profileOK = true
	}
	if profileOK {
		fmt.Printf("gitbash rm 已劫持 ✓ (%s)", w)
	} else {
		fmt.Printf("gitbash rm 未劫持（%s 不存在/非包装）", w)
	}
	fmt.Print(" + ")
	statusGitRmHook()
}

// ---- PowerShell ----

const psHookStart = "# rmguard-wrapper-start"
const psHookEnd = "# rmguard-wrapper-end"

// psHookTemplate 覆写 Remove-Item：优先走 rmguard（移桶/拒绝），失败抛错。
// [CmdletBinding()] 自动带公共参数(-ErrorAction/-Verbose 等)；-Force/-Recurse/-Confirm/-WhatIf
// 是 cmdlet 专属参数，必须显式声明（否则用户调用 -Force 会报"找不到参数"）。
// hook 体保持纯 ASCII（报错消息英文），PS 5.1 无 BOM 按 ANSI 读也不乱码。
// %RMGUARDEXE% 安装时替换为 rmguard.exe 绝对路径。
const psHookTemplate = psHookStart + `
function Remove-Item {
    [CmdletBinding()]
    param(
        [Parameter(Position=0, ValueFromPipeline=$true, ValueFromPipelineByPropertyName=$true)]
        [Alias('LiteralPath')]
        $Path,
        [switch]$Force,
        [switch]$Recurse,
        [switch]$Confirm,
        [switch]$WhatIf
    )
    process {
        $rmg = "%RMGUARDEXE%"
        if ($null -ne $Path -and (Test-Path $rmg)) {
            & $rmg rm $Path
            if ($LASTEXITCODE -ne 0) { throw "rmguard: refused to delete $Path" }
            return
        }
        Microsoft.PowerShell.Management\Remove-Item @PSBoundParameters
    }
}
` + psHookEnd

// psProfilePath 是 Windows PowerShell 5.1 的 profile（agent 常用）。
func psProfilePath() string {
	return filepath.Join(windowsHome(), "Documents", "WindowsPowerShell", "Microsoft.PowerShell_profile.ps1")
}

func installTargetPowerShell() error {
	if err := ensureRmGuardExe(); err != nil {
		return err
	}
	p := psProfilePath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	content := ""
	if b, err := os.ReadFile(p); err == nil {
		content = removePSHook(string(b))
	}
	hook := strings.ReplaceAll(psHookTemplate, "%RMGUARDEXE%", rmGuardExePath())
	if !strings.Contains(content, psHookStart) {
		content += "\n" + hook
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		return fmt.Errorf("写 PowerShell profile 失败: %w", err)
	}
	fmt.Printf("✓ powershell: Remove-Item 覆写 -> %s\n", p)
	fmt.Printf("  新 PowerShell 会话生效（$PROFILE 覆写对 -NoProfile 无效，靠下方一步到位 hook）\n")
	return installPwshHook()
}

func uninstallTargetPowerShell() error {
	p := psProfilePath()
	b, err := os.ReadFile(p)
	if err != nil || !strings.Contains(string(b), psHookStart) {
		fmt.Printf("powershell $PROFILE 未安装/无 rmguard hook，跳过\n")
		return nil
	}
	content := removePSHook(string(b))
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		return err
	}
	fmt.Printf("✓ powershell: 已移除 Remove-Item 覆写\n")
	if err := uninstallPwshHook(); err != nil {
		return err
	}
	removeRmGuardExe()
	return nil
}

// removePSHook 从 profile 内容中删除 rmguard hook 块（含前导换行）。
func removePSHook(s string) string {
	start := strings.Index(s, psHookStart)
	if start < 0 {
		return s
	}
	endRel := strings.Index(s[start:], psHookEnd)
	if endRel < 0 {
		return s
	}
	end := start + endRel + len(psHookEnd)
	if start > 0 && s[start-1] == '\n' {
		start--
	}
	return s[:start] + s[end:]
}

func statusPowerShell() {
	p := psProfilePath()
	profileOK := false
	if b, err := os.ReadFile(p); err == nil && strings.Contains(string(b), psHookStart) {
		profileOK = true
	}
	if profileOK {
		fmt.Printf("powershell Remove-Item 已劫持 ✓ ($PROFILE)")
	} else {
		fmt.Printf("powershell Remove-Item 未劫持（$PROFILE 无 hook）")
	}
	fmt.Print(" + ")
	statusPwshHook()
}

// ---- Python ----

// pySitePackages 定位 Python site-packages。
// 探测顺序：%LOCALAPPDATA%\Programs\Python\Python3*\Lib\site-packages → PATH 里的 python 推导 → 兜底 Python314。
func pySitePackages() string {
	local := filepath.Join(windowsHome(), "AppData", "Local", "Programs", "Python")
	if entries, err := os.ReadDir(local); err == nil {
		best := ""
		for _, e := range entries {
			if e.IsDir() && strings.HasPrefix(e.Name(), "Python3") {
				p := filepath.Join(local, e.Name(), "Lib", "site-packages")
				if best == "" || p > best {
					best = p
				}
			}
		}
		if best != "" {
			return best
		}
	}
	// PATH 里的 python → 推导 site-packages（覆盖 Conda/自定义安装）。
	if p, err := exec.LookPath("python"); err == nil {
		sp := filepath.Join(filepath.Dir(p), "Lib", "site-packages")
		if _, err := os.Stat(sp); err == nil {
			return sp
		}
	}
	return filepath.Join(local, "Python314", "Lib", "site-packages")
}

// pySiteCustomize 补丁 Python 删除 API → rmguard rm。%RMGUARDEXE% 安装时替换。
const pySiteCustomize = `# rmguard-wrapper
import os, subprocess, shutil
_RMG = r"%RMGUARDEXE%"
def _guard(p):
    r = subprocess.call([_RMG, "rm", str(p)])
    if r != 0:
        raise PermissionError("rmguard: 拒绝删除 %s" % p)
def _remove(p, *a, **kw):
    _guard(p); return None
def _rmdir(p, *a, **kw):
    _guard(p); return None
def _rmtree(p, *a, **kw):
    _guard(p); return None
os.remove = _remove
os.rmdir = _rmdir
shutil.rmtree = _rmtree
try:
    from pathlib import Path
    def _unlink(self, *a, **kw):
        _guard(self); return None
    def _rmdir_p(self, *a, **kw):
        _guard(self); return None
    Path.unlink = _unlink
    Path.rmdir = _rmdir_p
except Exception:
    pass
`

func installTargetPython() error {
	if err := ensureRmGuardExe(); err != nil {
		return err
	}
	sp := pySitePackages()
	if err := os.MkdirAll(sp, 0o755); err != nil {
		return err
	}
	sc := filepath.Join(sp, "sitecustomize.py")
	code := strings.ReplaceAll(pySiteCustomize, "%RMGUARDEXE%", rmGuardExePath())
	if err := os.WriteFile(sc, []byte(code), 0o644); err != nil {
		return fmt.Errorf("写 sitecustomize.py 失败: %w", err)
	}
	fmt.Printf("✓ python: sitecustomize.py 补丁 -> %s\n", sc)
	fmt.Printf("  os.remove/os.rmdir/shutil.rmtree/Path.unlink 现在走 rmguard\n")
	return nil
}

func uninstallTargetPython() error {
	sc := filepath.Join(pySitePackages(), "sitecustomize.py")
	b, err := os.ReadFile(sc)
	if err != nil || !strings.Contains(string(b), wrapperMarker) {
		fmt.Printf("python sitecustomize 未安装/非 rmguard，跳过\n")
		return nil
	}
	if err := os.Remove(sc); err != nil {
		return err
	}
	fmt.Printf("✓ python: 已移除 sitecustomize.py 补丁\n")
	removeRmGuardExe()
	return nil
}

func statusPython() {
	sc := filepath.Join(pySitePackages(), "sitecustomize.py")
	if b, err := os.ReadFile(sc); err == nil && strings.Contains(string(b), wrapperMarker) {
		fmt.Printf("python 删除 API 已劫持 ✓ (%s)\n", sc)
		return
	}
	fmt.Printf("python 删除 API 未劫持（%s 无 sitecustomize）\n", sc)
}

// ---- rm 目标（Unix）在 Windows 上的错误桩 ----

func installTargetRm() error   { return fmt.Errorf("目标 rm 仅支持 Unix") }
func uninstallTargetRm() error { return fmt.Errorf("目标 rm 仅支持 Unix") }
func statusRm()                { fmt.Println("rm: 仅支持 Unix") }

// ---- 清理 ----

// removeRmGuardExe 若所有目标的 hook 都已移除，则删 rmguard.exe。
func removeRmGuardExe() {
	gb := filepath.Join(installBinDir, "rm")
	ps := psProfilePath()
	py := filepath.Join(pySitePackages(), "sitecustomize.py")
	any := false
	if b, err := os.ReadFile(gb); err == nil && strings.Contains(string(b), wrapperMarker) {
		any = true
	}
	if b, err := os.ReadFile(ps); err == nil && strings.Contains(string(b), psHookStart) {
		any = true
	}
	if _, err := os.Stat(py); err == nil {
		any = true
	}
	if !any {
		os.Remove(rmGuardExePath())
	}
}
