//go:build !linux

package main

// mount_other.go — 非 Linux 平台分区监测。
// macOS/BSD: 用 statfs/getfsstat 枚举挂载点（TODO 实现）。
// Windows: 卷 API（TODO 实现）。
// 现阶段：编译可通过，put 返回"平台未支持"，待各平台实现。

import (
	"errors"
)

var errPlatformUnsupported = errors.New("rmguard: 此平台尚未支持分区监测（Linux 已支持；macOS/BSD 用 statfs，Windows 用卷 API，待实现）")

// readMounts 非 Linux 暂未实现。
func readMounts() ([]mountInfo, error) {
	return nil, errPlatformUnsupported
}
