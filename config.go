package main

// config.go — 模式/回收站由配置文件决定（不是靠参数，防止哪天忘了）。
// 配置文件: ~/.config/rmguard/config (key=value, 无依赖)

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Config 是 rmguard 的持久配置。
type Config struct {
	Mode          string // per-partition(默认) | unified
	TrashDir      string // unified 模式下的唯一回收站；空则用 ~/.rmguard-trash
	Cross         bool   // 是否允许跨分区（默认拒绝）
	Policy        string // move(默认) | passthrough(真删透传) | centralized(中心化跨区) | refuse(拒绝删除,文件不动)
	Protected     string // 受保护路径(逗号分隔), 禁止删除; 空=默认列表
	AutoPurgeAge  int    // 自动清理: 条目超过 N 天自动真删; 0=关闭(默认, 手动)
	AutoPurgeSize int64  // 自动清理: 回收站总大小超过该字节数, 从最旧开始清; 0=关闭
	Targets       string // 拦截目标(逗号分隔): gitbash|powershell|python; 空=平台默认
}

func defaultConfig() Config {
	protected := "/,/bin,/usr,/etc,/lib,/lib64,/sbin,/boot,/proc,/sys,/dev,/run"
	if isWindowsRuntime() {
		// Windows: 保护系统目录入口（精确匹配，可还原到回收站仍不碰这些根）。
		protected = `C:\,C:\Windows,C:\Program Files,C:\Program Files (x86),C:\ProgramData`
	}
	return Config{
		Mode:      "per-partition",
		Cross:     false,
		Policy:    "move",
		Protected: protected,
	}
}

// userConfigDirFn 是可注入的 os.UserConfigDir（测试可模拟错误）。
var userConfigDirFn = os.UserConfigDir

// userHomeDirFn 是可注入的 os.UserHomeDir（测试可模拟错误）。
var userHomeDirFn = os.UserHomeDir

// configPath 返回配置文件路径。
func configPath() (string, error) {
	xdg, err := userConfigDirFn()
	if err != nil || xdg == "" {
		home, herr := userHomeDirFn()
		if herr != nil {
			return "", herr
		}
		xdg = filepath.Join(home, ".config")
	}
	return filepath.Join(xdg, "rmguard", "config"), nil
}

// loadConfig 读取配置；无配置时用默认。
func loadConfig() (Config, error) {
	cfg := defaultConfig()
	p, err := configPath()
	if err != nil {
		return cfg, err
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return cfg, nil // 无配置文件 -> 默认
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		kv := strings.SplitN(line, "=", 2)
		if len(kv) != 2 {
			continue
		}
		key, val := strings.TrimSpace(kv[0]), strings.TrimSpace(kv[1])
		switch key {
		case "mode":
			cfg.Mode = val
		case "trash-dir":
			cfg.TrashDir = val
		case "cross":
			cfg.Cross = val == "true" || val == "1" || val == "yes"
		case "policy":
			cfg.Policy = val
		case "protected":
			cfg.Protected = val
		case "auto-purge-age":
			cfg.AutoPurgeAge, _ = strconv.Atoi(val)
		case "auto-purge-size":
			cfg.AutoPurgeSize = parseSize(val)
		case "targets":
			cfg.Targets = val
		}
	}
	if cfg.Mode != "per-partition" && cfg.Mode != "unified" {
		cfg.Mode = "per-partition"
	}
	if cfg.Policy != "move" && cfg.Policy != "passthrough" && cfg.Policy != "centralized" && cfg.Policy != "refuse" {
		cfg.Policy = "move"
	}
	if cfg.Protected == "" {
		cfg.Protected = defaultConfig().Protected
	}
	return cfg, nil
}

// saveConfig 写配置。
func saveConfig(cfg Config) error {
	p, err := configPath()
	if err != nil {
		return err
	}
	os.MkdirAll(filepath.Dir(p), 0o755)
	content := fmt.Sprintf("mode=%s\ntrash-dir=%s\ncross=%v\npolicy=%s\nprotected=%s\nauto-purge-age=%d\nauto-purge-size=%d\ntargets=%s\n",
		cfg.Mode, cfg.TrashDir, cfg.Cross, cfg.Policy, cfg.Protected, cfg.AutoPurgeAge, cfg.AutoPurgeSize, cfg.Targets)
	return os.WriteFile(p, []byte(content), 0o644)
}

// parseSize 解析 "10G"/"100M"/"512K"/"1024" 为字节数；空/非法返回 0。
func parseSize(s string) int64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	mult := int64(1)
	last := s[len(s)-1]
	switch {
	case last == 'G' || last == 'g':
		mult, s = 1<<30, s[:len(s)-1]
	case last == 'M' || last == 'm':
		mult, s = 1<<20, s[:len(s)-1]
	case last == 'K' || last == 'k':
		mult, s = 1<<10, s[:len(s)-1]
	}
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil {
		return 0
	}
	return n * mult
}

// cmdConfig 显示/设置配置。
func cmdConfig(args []string) {
	cfg, _ := loadConfig()
	// rmguard config [mode=unified] [trash-dir=xxx] [cross=true] [policy=move|passthrough|centralized|refuse] [protected=/a,/b] [auto-purge-age=30] [auto-purge-size=10G]
	if len(args) == 0 {
		p, _ := configPath()
		fmt.Printf("配置文件: %s\n", p)
		fmt.Printf("mode=%s\n", cfg.Mode)
		fmt.Printf("trash-dir=%s\n", cfg.TrashDir)
		fmt.Printf("cross=%v\n", cfg.Cross)
		fmt.Printf("policy=%s\n", cfg.Policy)
		fmt.Printf("protected=%s\n", cfg.Protected)
		fmt.Printf("auto-purge-age=%d\n", cfg.AutoPurgeAge)
		fmt.Printf("auto-purge-size=%d\n", cfg.AutoPurgeSize)
		fmt.Printf("targets=%s\n", cfg.Targets)
		return
	}
	for _, a := range args {
		kv := strings.SplitN(a, "=", 2)
		if len(kv) != 2 {
			continue
		}
		switch kv[0] {
		case "mode":
			if kv[1] != "per-partition" && kv[1] != "unified" {
				fmt.Fprintf(os.Stderr, "mode 必须 per-partition|unified\n")
				continue
			}
			cfg.Mode = kv[1]
		case "trash-dir":
			cfg.TrashDir = kv[1]
		case "cross":
			cfg.Cross = kv[1] == "true" || kv[1] == "1"
		case "policy":
			if kv[1] != "move" && kv[1] != "passthrough" && kv[1] != "centralized" && kv[1] != "refuse" {
				fmt.Fprintf(os.Stderr, "policy 必须 move|passthrough|centralized|refuse\n")
				continue
			}
			cfg.Policy = kv[1]
		case "protected":
			cfg.Protected = kv[1]
		case "auto-purge-age":
			cfg.AutoPurgeAge, _ = strconv.Atoi(kv[1])
		case "auto-purge-size":
			cfg.AutoPurgeSize = parseSize(kv[1])
		case "targets":
			cfg.Targets = kv[1]
		}
	}
	if err := saveConfig(cfg); err != nil {
		fatal(err)
	}
	fmt.Printf("✓ 已保存配置: mode=%s trash-dir=%s cross=%v policy=%s auto-purge-age=%d auto-purge-size=%d targets=%s\n",
		cfg.Mode, cfg.TrashDir, cfg.Cross, cfg.Policy, cfg.AutoPurgeAge, cfg.AutoPurgeSize, cfg.Targets)
}
