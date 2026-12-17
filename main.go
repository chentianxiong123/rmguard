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
	case "help", "-h", "--help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "未知命令: %s\n\n", cmd)
		usage()
		os.Exit(1)
	}
}

// cmdPut 把文件移进同分区回收站。跳过 rm 的选项(-rf 等)，支持 --cross / --trash-dir。
func cmdPut(args []string) {
	allowCross := false
	trashOverride := ""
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
			case a == "--trash-dir" && i+1 < len(args):
				i++
				trashOverride = args[i]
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
		fatal("用法: rmguard put <path...> [--cross] [--trash-dir <dir>]")
	}
	for _, p := range paths {
		if err := put(p, allowCross, trashOverride); err != nil {
			fmt.Fprintf(os.Stderr, "✗ %s: %v\n", p, err)
		} else {
			fmt.Printf("✓ %s -> 回收站\n", p)
		}
	}
}

func usage() {
	fmt.Print(`rmguard — 防 rm 误删 · 同分区回收站

用法:
  rmguard put <path...> [--cross]   移进同分区回收站(--cross 允许跨分区=拷贝+删)
  rmguard install                   劫持 rm(改名备份原 rm + 装包装)
  rmguard uninstall                 卸载并还原原 rm(逐字节)
  rmguard list                      列出回收站条目
  rmguard restore <名字>            还原
  rmguard purge [--age N]           真删(默认全部; --age N 只删 N 天前)
  rmguard status                    显示状态与占用

说明:
  - 原 rm 只改名备份为 <rm>.real, 永不删除, 随时可还原。
  - 真删走 <rm>.real (RMGUARD_REAL=1 或 purge), 包装自己不实现删除。
`)
}

func fatal(v any) {
	fmt.Fprintln(os.Stderr, "错误:", v)
	os.Exit(1)
}
