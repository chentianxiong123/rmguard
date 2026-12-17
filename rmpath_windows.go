//go:build windows

package main

// rmpath_windows.go — Windows：没有可劫持的 rm。
// cmdInstall 检测空列表后给出清晰提示（不静默、不误装）。
// 将来若要支持，可改为劫持 cmd.exe 的 del/erase，或提供 rmguard put 手动进桶。

var rmPaths = []string{}

// installBinDir 在 Windows 上暂不用（无 rm 可装包装）。
var installBinDir = ""
