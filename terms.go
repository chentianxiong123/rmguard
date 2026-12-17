package main

// terms.go — 使用条款 + 确定性确认（同意门槛 + 破坏性操作显式确认）。
//
// 因为 rmguard 劫持系统 rm（破坏性/系统级），所有破坏性操作都需要：
//  1. 同意条款：rmguard terms 查看，rmguard agree 接受（写标记文件）。
//  2. 显式确认：interactive [y/N]（默认 No）或 --yes（脚本/CI 确定性通过）。
//
// 破坏性操作 = install / uninstall / purge / switch / config(policy=passthrough,
// cross=true, auto-purge-*非0)。日常 rm 包装与 put/restore/list/status/stats 不拦截
// （可逆/安全）。

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// termsText 使用条款。
const termsText = `rmguard 使用条款（务必阅读）

1. rmguard 拦截系统 rm，把删除改为"移进回收站"（同分区 rename，可还原）。
   原 rm 只改名备份为 <rm>.real，永不删除，可随时逐字节还原。
2. 默认不自动销毁数据：只有显式 purge（或可选 auto-purge-*）才真删。
3. 回收站占用磁盘空间，需定期 purge 清理；恢复用 rmguard restore。
4. 跨分区删除默认拒绝；--cross / cross=true 时退化为"拷贝+删"，
   拷贝中途失败源文件仍保留（不丢数据）。
5. 安装/卸载/真删/切换模式等破坏性操作需显式确认（默认拒绝）；
   脚本可用 --yes 确定性通过（但仍需先 rmguard agree）。
6. 使用 rmguard 前请先同意本条款：rmguard agree
`

// stdin 是可注入的标准输入（测试可模拟 y/n 回答）。
var stdin io.Reader = os.Stdin

// agreedPath 返回同意标记路径（与配置同目录）。
func agreedPath() string {
	p, _ := configPath()
	return filepath.Join(filepath.Dir(p), "agreed")
}

// isAgreed 是否已同意条款。
func isAgreed() bool {
	_, err := os.Stat(agreedPath())
	return err == nil
}

// cmdAgree 接受条款（写标记）。
func cmdAgree() {
	p := agreedPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		fatal(err)
	}
	if err := os.WriteFile(p, []byte("agreed\n"), 0o644); err != nil {
		fatal(err)
	}
	fmt.Println("✓ 已同意条款。破坏性操作（install/purge/switch/config 危险项）现可用。")
}

// cmdTerms 显示条款。
func cmdTerms() {
	fmt.Print(termsText)
}

// requireAgreed 检查是否已同意条款；未同意则给出清晰提示并返回 false。
func requireAgreed(op string) bool {
	if isAgreed() {
		return true
	}
	fmt.Fprintf(os.Stderr, "错误: %s 需要先同意使用条款。\n", op)
	fmt.Fprintln(os.Stderr, "  查看条款: rmguard terms")
	fmt.Fprintln(os.Stderr, "  同意条款: rmguard agree")
	return false
}

// confirm 确定性确认：--yes 通过；否则 interactive [y/N]，默认 No。
func confirm(msg string, yes bool) bool {
	if yes {
		return true
	}
	fmt.Fprintf(os.Stderr, "%s [y/N]: ", msg)
	br := bufio.NewReader(stdin)
	line, _ := br.ReadString('\n')
	line = strings.TrimSpace(line)
	return strings.EqualFold(line, "y") || strings.EqualFold(line, "yes")
}

// stripYes 从参数里提取 --yes/-y（移除并返回是否通过）。
func stripYes(args []string) ([]string, bool) {
	var rest []string
	yes := false
	for _, a := range args {
		if a == "--yes" || a == "-y" {
			yes = true
		} else {
			rest = append(rest, a)
		}
	}
	return rest, yes
}

// dangerousConfigKV 判断某 config key=value 是否启用破坏性行为（需同意条款）。
func dangerousConfigKV(kv string) bool {
	key, val, _ := strings.Cut(strings.TrimSpace(kv), "=")
	switch key {
	case "policy":
		return val == "passthrough"
	case "cross":
		return val == "true"
	case "auto-purge-age":
		n, _ := strconv.Atoi(val)
		return n > 0
	case "auto-purge-size":
		return parseSize(val) > 0
	}
	return false
}

// configNeedsAgree 检查 config 参数里是否有破坏性项。
func configNeedsAgree(args []string) bool {
	for _, a := range args {
		if strings.Contains(a, "=") && dangerousConfigKV(a) {
			return true
		}
	}
	return false
}
