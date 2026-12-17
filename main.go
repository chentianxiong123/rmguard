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
	case "rm":
		cmdRm(args) // 包装入口(策略引擎)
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
	case "stats":
		cmdStats()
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

// knownRmFlags 是 rm 的选项，put 要跳过；其余 "-" 开头视为路径(处理 -foo 文件名)。
var knownRmFlags = map[string]bool{
	"-r": true, "-R": true, "-f": true, "-i": true, "-I": true,
	"-d": true, "-v": true, "--recursive": true, "--force": true,
	"--interactive": true, "--dir": true, "--verbose": true, "--one-file-system": true,
	"--preserve-root": true, "--no-preserve-root": true, "--help": true, "--version": true,
}

// cmdPut 把文件移进回收站。策略/位置来自配置文件，参数只作一次性覆盖。
func cmdPut(args []string) {
	maybeAutoPurge() // 访问时按配置自动清理（默认关闭=手动）
	cfg, _ := loadConfig()
	endOpts := false
	var paths []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !endOpts {
			switch {
			case a == "--":
				endOpts = true
			case a == "--cross":
				cfg.Cross = true
			case a == "--mode" && i+1 < len(args):
				i++
				cfg.Mode = args[i]
			case a == "--trash-dir" && i+1 < len(args):
				i++
				cfg.TrashDir = args[i]
			case a == "--policy" && i+1 < len(args):
				i++
				cfg.Policy = args[i]
			case strings.HasPrefix(a, "-"):
				if !knownRmFlags[a] && !strings.HasPrefix(a, "--") {
					// 不是已知 rm 选项、也不是长选项: 视为路径(处理 -foo)
					paths = append(paths, a)
				}
				// 已知 rm 选项或 --xxx 长选项: 跳过
			default:
				paths = append(paths, a)
			}
		} else {
			paths = append(paths, a)
		}
	}
	if len(paths) == 0 {
		fatal("用法: rmguard put <path...> [--cross] [--mode per-partition|unified] [--trash-dir <dir>]")
	}
	if cfg.Mode != "per-partition" && cfg.Mode != "unified" {
		fatal("mode 必须是 per-partition 或 unified")
	}
	for _, p := range paths {
		if err := put(p, cfg); err != nil {
			fmt.Fprintf(os.Stderr, "✗ %s: %v\n", p, err)
		} else {
			fmt.Printf("✓ %s -> 回收站 (%s)\n", p, cfg.Mode)
		}
	}
}

// cmdRm 是包装 rm 的入口（策略引擎）。包装 = 薄壳 `exec rmguard rm "$@"`。
// 策略(配置文件 policy):
//   - move(默认): 移到回收站（按 mode）
//   - passthrough: 真删透传（走原 rm，不回收）
//   - centralized: 中心化跨区移动（统一桶 + 允许跨分区拷贝）
func cmdRm(args []string) {
	cfg, _ := loadConfig()
	switch cfg.Policy {
	case "passthrough":
		// 真删透传：直接 exec 原 rm，保留全部参数与退出码
		execRealRm(args)
	case "centralized":
		cfg.Mode = "unified"
		cfg.Cross = true
		cmdPut(args)
	default: // move
		cmdPut(args)
	}
}

func usage() {
	fmt.Print(`rmguard — 防 rm 误删 · 同分区回收站

用法:
  rmguard put <path...> [--cross] [--mode per-partition|unified] [--trash-dir <dir>]
                                   移进回收站
  rmguard rm <path...>             包装 rm 入口(策略引擎, 由安装的包装调用)
  rmguard install                   劫持 rm(改名备份原 rm + 装薄壳包装)
  rmguard uninstall                 卸载并还原原 rm(逐字节)
  rmguard list                      列出回收站条目(按删除时间排序)
  rmguard restore <名字>            还原
  rmguard purge [--age N]           真删(默认全部; --age N 只删 N 天前)
  rmguard status                    显示状态与占用(含包装被覆盖检测)
  rmguard config [key=value...]     查看/设置配置(策略由配置文件决定, 非参数)
  rmguard switch per-partition|unified  切换模式并同步回收位置

配置(默认 ~/.config/rmguard/config):
  mode=per-partition   per-partition=分区桶 | unified=统一桶
  trash-dir=           unified 的唯一回收站(空=~/.rmguard-trash)
  cross=false          是否允许跨分区(默认拒绝)
  policy=move          包装策略: move=移到桶 | passthrough=真删透传 | centralized=中心化跨区
  protected=/bin,/usr,/etc,...  受保护路径(精确匹配, 禁止删除; 含根/挂载点)

说明:
  - 原 rm 只改名备份为 <rm>.real, 永不删除, 随时可还原。
  - 包装是薄壳 exec rmguard rm, 策略全部在 Go 里读配置(不靠易误设的 env)。
  - 真删走原 rm(passthrough 或 purge), 包装自己不实现删除。
`)
}

func fatal(v any) {
	fmt.Fprintln(os.Stderr, "错误:", v)
	os.Exit(1)
}
