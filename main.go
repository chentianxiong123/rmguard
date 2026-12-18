package main

// main.go — rmguard CLI 入口
// 纯 CLI。宿主机编译（CGO_ENABLED=0 静态），容器里只跑二进制。

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// exit 是可覆盖的 os.Exit（测试可捕获退出码而不退出进程）。
var exit = os.Exit

func main() {
	// PowerShell 一步到位 hook：rmguard.exe 被当 pwsh.exe/powershell.exe 调用
	//（原位替换后 argv[0] 基名为 pwsh.exe）→ 注入 Remove-Item 覆写后转发真 pwsh.exe(.real)。
	if isPwshInvocation() {
		exit(cmdPwsh(os.Args[1:]))
	}
	// Git Bash rm 一步到位 hook：rmguard.exe 被当 rm.exe（usr\bin\rm.exe 原位副本）
	// → 策略引擎（转发真 rm.exe.real）。
	if isRmInvocation() {
		exit(cmdRm(os.Args[1:]))
	}
	exit(run(os.Args[1:]))
}

// run 执行命令并返回退出码（可测；main 只是薄壳 os.Exit(run(...))）。
func run(args []string) int {
	if len(args) < 1 {
		usage()
		return 1
	}
	cmd := args[0]
	rest := args[1:]
	switch cmd {
	case "put":
		return cmdPut(rest)
	case "rm":
		return cmdRm(rest) // 包装入口(策略引擎)
	case "install":
		rest, yes := stripYes(rest)
		targets, rest := stripTargets(rest) // stripTargets 返回 (targets, rest)
		installTargetsOverride = targets
		if !requireAgreed("install") {
			return 1
		}
		if !confirm("安装将劫持删除入口（可还原）。继续?", yes) {
			return 1
		}
		cmdInstall()
	case "uninstall":
		rest, yes := stripYes(rest)
		targets, _ := stripTargets(rest) // stripTargets 返回 (targets, rest)
		installTargetsOverride = targets
		if !confirm("卸载并还原删除入口。继续?", yes) {
			return 1
		}
		cmdUninstall()
	case "list":
		cmdList()
	case "restore":
		if len(rest) == 0 {
			fatal("用法: rmguard restore <名字>")
		}
		return cmdRestore(rest[0])
	case "purge":
		rest, yes := stripYes(rest)
		if !requireAgreed("purge") {
			return 1
		}
		if !confirm("真删回收站条目（不可逆）。继续?", yes) {
			return 1
		}
		age := 0
		for i, a := range rest {
			if a == "--age" && i+1 < len(rest) {
				age, _ = strconv.Atoi(rest[i+1])
			}
		}
		return cmdPurge(age)
	case "status":
		cmdStatusInstall()
		cmdStatus()
	case "stats":
		cmdStats()
	case "switch":
		rest, yes := stripYes(rest)
		if len(rest) == 0 {
			fatal("用法: rmguard switch per-partition|unified")
		}
		if !confirm("切换模式并迁移现有回收站条目。继续?", yes) {
			return 1
		}
		cmdSwitch(rest[0])
	case "config":
		if configNeedsAgree(rest) && !requireAgreed("config 破坏性项") {
			return 1
		}
		cmdConfig(rest)
	case "agree":
		cmdAgree()
	case "terms":
		cmdTerms()
	case "help", "-h", "--help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "未知命令: %s\n\n", cmd)
		usage()
		return 1
	}
	return 0
}

// isRmFlag 判断是否 rm 选项（短选项组合如 -rf，或长选项 --xxx）。
// 未知短选项组合（如 -foo）视为路径，处理 "-" 开头文件名。
func isRmFlag(a string) bool {
	if strings.HasPrefix(a, "--") {
		return true // 长选项跳过
	}
	if !strings.HasPrefix(a, "-") || len(a) < 2 {
		return false
	}
	for _, c := range a[1:] {
		if !strings.ContainsRune("rRfIiDdv", c) {
			return false // 含非已知短选项字符 → 可能是 -foo 路径
		}
	}
	return true
}

// cmdPut 把文件移进回收站。策略/位置来自配置文件，参数只作一次性覆盖。
// 返回退出码（0=全部成功, 1=有失败）。
func cmdPut(args []string) int {
	maybeAutoPurge() // 访问时按配置自动清理（默认关闭=手动）
	cfg, _ := loadConfig()
	return putArgs(args, cfg)
}

// putArgs 解析 rm 风格参数并执行 put（cfg 由调用方决定，可被覆盖）。
// parseRmArgs 解析 rm/put 参数：提取路径 + 处理 --cross/--mode/--trash-dir/--policy（更新 cfg）。
// putArgs 与 cmdRm(refuse) 共用同一路径解析，避免策略分支各自实现。
func parseRmArgs(args []string, cfg Config) ([]string, Config) {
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
				if !isRmFlag(a) {
					// 不是 rm 选项: 视为路径(处理 -foo 文件名)
					paths = append(paths, a)
				}
				// rm 选项: 跳过
			default:
				paths = append(paths, a)
			}
		} else {
			paths = append(paths, a)
		}
	}
	return paths, cfg
}

func putArgs(args []string, cfg Config) int {
	paths, cfg := parseRmArgs(args, cfg)
	if len(paths) == 0 {
		fatal("用法: rmguard put <path...> [--cross] [--mode per-partition|unified] [--trash-dir <dir>]")
	}
	if cfg.Mode != "per-partition" && cfg.Mode != "unified" {
		fatal("mode 必须是 per-partition 或 unified")
	}
	fail := 0
	for _, p := range paths {
		if err := put(p, cfg); err != nil {
			fmt.Fprintf(os.Stderr, "✗ %s: %v\n", p, err)
			fail++
		} else {
			fmt.Printf("✓ %s -> 回收站 (%s)\n", p, cfg.Mode)
		}
	}
	if fail > 0 {
		return 1
	}
	return 0
}

// cmdRm 是包装 rm 的入口（策略引擎）。包装 = 薄壳 `exec rmguard rm "$@"`。
// 策略(配置文件 policy):
//   - move(默认): 移到回收站（按 mode）
//   - passthrough: 真删透传（走原 rm，不回收）
//   - centralized: 中心化跨区移动（统一桶 + 允许跨分区拷贝）
func cmdRm(args []string) int {
	cfg, _ := loadConfig()
	switch cfg.Policy {
	case "passthrough":
		// 真删透传：直接 exec 原 rm，保留全部参数与退出码
		execRealRm(args)
		return 0 // exec 成功不返回；失败 fatal
	case "centralized":
		cfg.Mode = "unified"
		cfg.Cross = true
		return putArgs(args, cfg)
	case "refuse":
		// 拒绝删除：文件不动，报错，非零退出（hook 据此抛错/拒绝）。
		paths, _ := parseRmArgs(args, cfg)
		if len(paths) == 0 {
			fmt.Fprintln(os.Stderr, "rmguard: 没有要删除的路径")
			return 1
		}
		for _, p := range paths {
			fmt.Fprintf(os.Stderr, "✗ rmguard: 拒绝删除 %s (policy=refuse, 文件不动)\n", p)
		}
		return 1
	default: // move
		return putArgs(args, cfg)
	}
}

func usage() {
	fmt.Print(`rmguard — 防 rm 误删 · 同分区回收站 · 永不自动销毁数据

用法:
  rmguard put <path...> [--cross] [--mode per-partition|unified] [--trash-dir <dir>]
                                   移进回收站
  rmguard rm <path...>             包装 rm 入口(策略引擎, 由安装的包装调用)
  rmguard install [--target ...]   劫持删除入口(可还原)
                                   目标: rm(Unix) | gitbash,powershell,python(Windows)
                                   默认: Unix=rm, Windows=gitbash,powershell,python
  rmguard uninstall [--target ...] 卸载并还原删除入口
  rmguard list                      列出回收站条目(按删除时间排序)
  rmguard restore <名字>            还原(目标已存在拒绝覆盖)
  rmguard purge [--age N]           真删(默认全部; --age N 只删 N 天前)
  rmguard status                    显示状态与占用(含包装被覆盖检测)
  rmguard stats                     统计(总数/大小/按删除日期)
  rmguard switch per-partition|unified  切换模式并迁移回收位置
  rmguard config [key=value...]     查看/设置配置(策略由配置文件决定, 非参数)
  rmguard terms                     查看使用条款(破坏性操作需先同意)
  rmguard agree                     同意条款(install/purge/switch/危险配置前必须)

破坏性操作需显式确认: 交互输入 y(默认 No) 或 --yes(脚本确定性通过)。
  覆盖: install / uninstall / purge / switch / config(policy=passthrough, cross=true, auto-purge-*非0)

配置(默认 ~/.config/rmguard/config):
  mode=per-partition   per-partition=分区桶 | unified=统一桶
  trash-dir=           unified 的唯一回收站(空=~/.rmguard-trash)
  cross=false          是否允许跨分区(默认拒绝)
  policy=move          包装策略: move=移到桶 | passthrough=真删透传 | centralized=中心化跨区
  protected=/bin,/usr,/etc,...  受保护路径(精确匹配, 禁止删除; 含根/挂载点)
  auto-purge-age=0     自动清理: 条目超 N 天真删(0=关, 默认手动)
  auto-purge-size=0    自动清理: 回收站超字节数从最旧清(0=关; 可写 10G/100M)
  targets=             拦截目标(逗号分隔, Windows): gitbash,powershell,python
                       Windows 上 agent 命令工具: Git Bash rm / PowerShell Remove-Item;
                       想拦 Python 删除 API(os.remove 等)加 python。
                       空=平台默认(Windows=三个全装, Unix=rm)

说明:
  - 原 rm 只改名备份为 <rm>.real, 永不删除, 随时可还原。
  - 包装是薄壳 exec rmguard rm, 策略全部在 Go 里读配置(不靠易误设的 env)。
  - 真删走原 rm(passthrough 或 purge), 包装自己不实现删除。
`)
}

// fatal 打印错误并退出 1。测试可覆盖它来捕获错误而不退出进程。
var fatal = func(v any) {
	fmt.Fprintln(os.Stderr, "错误:", v)
	exit(1)
}
