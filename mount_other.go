//go:build !linux

package main

// mount_other.go — 非 Linux 平台的分区监测（macOS/Windows/BSD）。
//
// 现状：分区监测尚未实现（macOS/BSD 用 statfs/getfsstat，Windows 用卷 API —— TODO）。
// 为了"容易支持其他系统"：此处降级为**单卷假设**（fallbackMounts），
// 保证单卷机器可用；跨卷时 os.Rename 返回 EXDEV，由 put 清晰报错，绝不静默丢数据。
// 要实现真分区监测，只需在此文件实现 readMounts 返回真实挂载表即可。

// readMounts 非 Linux：单卷降级。
func readMounts() ([]mountInfo, error) {
	return fallbackMounts(), nil
}
