package main

// main.go — rmguard CLI 入口
// 纯 CLI。宿主机编译（CGO_ENABLED=0 静态），容器里只跑二进制。

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(1)
	}
	cmd := os.Args[1]
	args := os.Args[2:]
	switch cmd {
	case "put":
		cmdPut(args)
	case "install":
		cmdInstall()
	case "uninstall":
		cmdUninstall()
	case "list":
		cmdList()
	case "restore":
		if len(args) == 0 {
			fatal("用法: rmguard restore <名字>")
		}
		cmdRestore(args[0])
	case "purge":
		age := 0
		for i, a := range args {
			if a == "--age" && i+1 < len(args) {
				age, _ = strconv.Atoi(args[i+1])
			}
		}
		cmdPurge(age)
	case "status":
		cmdStatusInstall()
		cmdStatus()
	case "switch":
		if len(args) == 0 {
			fatal("用法: rmguard switch per-partition|unified")
		}
		cmdSwitch(args[0])
	case "config":
		cmdConfig(args)
	case "help", "-h", "--help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "未知命令: %s\n\n", cmd)
		usage()
		os.Exit(1)
	}
}

// cmdPut 把文件移进回收站。模式/跨分区/回收目录默认来自配置文件，参数只作一次性覆盖。
func cmdPut(args []string) {
	cfg, _ := loadConfig()
	allowCross := cfg.Cross
	mode := cfg.Mode
	trashDir := cfg.TrashDir
	endOpts := false
	var paths []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !endOpts {
			switch {
			case a == "--":
				endOpts = true
			case a == "--cross":
				allowCross = true
			case a == "--mode" && i+1 < len(args):
				i++
				mode = args[i]
			case a == "--trash-dir" && i+1 < len(args):
				i++
				trashDir = args[i]
			case strings.HasPrefix(a, "-"):
				continue // rm 的选项，跳过
			default:
				paths = append(paths, a)
			}
		} else {
			paths = append(paths, a)
		}
	}
	if len(paths) == 0 {
		fatal("用法: rmguard put <path...> [--mode per-partition|unified] [--trash-dir <dir>] [--cross]")
	}
	if mode != "per-partition" && mode != "unified" {
		fatal("mode 必须是 per-partition 或 unified")
	}
	for _, p := range paths {
		if err := put(p, allowCross, mode, trashDir); err != nil {
			fmt.Fprintf(os.Stderr, "✗ %s: %v\n", p, err)
		} else {
			fmt.Printf("✓ %s -> 回收站 (%s)\n", p, mode)
		}
	}
}

func usage() {
	fmt.Print(`rmguard — 防 rm 误删 · 同分区回收站

用法:
  rmguard put <path...> [--mode per-partition|unified] [--trash-dir <dir>] [--cross]
                                  移进回收站
                                  模式: per-partition=分区桶(默认, 同分区rename原子)
                                        unified=统一桶(单一回收站, 跨分区默认拒绝)
  rmguard install                   劫持 rm(改名备份原 rm + 装包装)
  rmguard uninstall                 卸载并还原原 rm(逐字节)
  rmguard list                      列出回收站条目
  rmguard restore <名字>            还原
  rmguard purge [--age N]           真删(默认全部; --age N 只删 N 天前)
  rmguard status                    显示状态与占用
  rmguard config [key=value...]     查看/设置配置(模式由配置文件决定, 非参数)
  rmguard switch per-partition|unified  切换模式并同步回收位置

配置(默认 ~/.config/rmguard/config):
  mode=per-partition   per-partition=分区桶 | unified=统一桶
  trash-dir=           unified 的唯一回收站(空=~/.rmguard-trash)
  cross=false          是否允许跨分区(默认拒绝)

说明:
  - 原 rm 只改名备份为 <rm>.real, 永不删除, 随时可还原。
  - 真删走 <rm>.real (RMGUARD_REAL=1 或 purge), 包装自己不实现删除。
`)
}

func fatal(v any) {
	fmt.Fprintln(os.Stderr, "错误:", v)
	os.Exit(1)
}
