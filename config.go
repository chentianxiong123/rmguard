package main

// config.go — 模式/回收站由配置文件决定（不是靠参数，防止哪天忘了）。
// 配置文件: ~/.config/rmguard/config (key=value, 无依赖)

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Config 是 rmguard 的持久配置。
type Config struct {
	Mode      string // per-partition(默认) | unified
	TrashDir  string // unified 模式下的唯一回收站；空则用 ~/.rmguard-trash
	Cross     bool   // 是否允许跨分区（默认拒绝）
	Policy    string // move(默认) | passthrough(真删透传) | centralized(中心化跨区)
	Protected string // 受保护路径(逗号分隔), 禁止删除; 空=默认列表
}

func defaultConfig() Config {
	return Config{
		Mode:      "per-partition",
		Cross:     false,
		Policy:    "move",
		Protected: "/,/bin,/usr,/etc,/lib,/lib64,/sbin,/boot,/proc,/sys,/dev,/run",
	}
}

// configPath 返回配置文件路径。
func configPath() (string, error) {
	xdg, err := os.UserConfigDir()
	if err != nil || xdg == "" {
		home, _ := os.UserHomeDir()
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
		}
	}
	if cfg.Mode != "per-partition" && cfg.Mode != "unified" {
		cfg.Mode = "per-partition"
	}
	if cfg.Policy != "move" && cfg.Policy != "passthrough" && cfg.Policy != "centralized" {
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
	content := fmt.Sprintf("mode=%s\ntrash-dir=%s\ncross=%v\npolicy=%s\nprotected=%s\n",
		cfg.Mode, cfg.TrashDir, cfg.Cross, cfg.Policy, cfg.Protected)
	return os.WriteFile(p, []byte(content), 0o644)
}

// cmdConfig 显示/设置配置。
func cmdConfig(args []string) {
	cfg, _ := loadConfig()
	// rmguard config [mode=unified] [trash-dir=xxx] [cross=true] [policy=move] [protected=/a,/b]
	if len(args) == 0 {
		p, _ := configPath()
		fmt.Printf("配置文件: %s\n", p)
		fmt.Printf("mode=%s\n", cfg.Mode)
		fmt.Printf("trash-dir=%s\n", cfg.TrashDir)
		fmt.Printf("cross=%v\n", cfg.Cross)
		fmt.Printf("policy=%s\n", cfg.Policy)
		fmt.Printf("protected=%s\n", cfg.Protected)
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
			if kv[1] != "move" && kv[1] != "passthrough" && kv[1] != "centralized" {
				fmt.Fprintf(os.Stderr, "policy 必须 move|passthrough|centralized\n")
				continue
			}
			cfg.Policy = kv[1]
		case "protected":
			cfg.Protected = kv[1]
		}
	}
	if err := saveConfig(cfg); err != nil {
		fatal(err)
	}
	fmt.Printf("✓ 已保存配置: mode=%s trash-dir=%s cross=%v policy=%s protected=%s\n",
		cfg.Mode, cfg.TrashDir, cfg.Cross, cfg.Policy, cfg.Protected)
}
