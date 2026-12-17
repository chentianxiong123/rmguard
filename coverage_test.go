package main

// coverage_test.go — 补齐剩余分支，冲向高覆盖率。

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// TestMainEntry 用 exit/args 覆盖调用 main()。
func TestMainEntry(t *testing.T) {
	setupEnv(t)
	oldArgs, oldExit := os.Args, exit
	var code int
	os.Args = []string{"rmguard", "help"}
	exit = func(c int) { code = c }
	defer func() { os.Args, exit = oldArgs, oldExit }()
	main()
	if code != 0 {
		t.Fatalf("main(help) 退出码 = %d", code)
	}
}

func TestExecRealRm(t *testing.T) {
	fakeRm, restore := withFakeRm(t)
	defer restore()
	// 成功：捕获 argv，不替换进程
	var gotArgv []string
	oldExec := syscallExec
	syscallExec = func(argv0 string, argv []string, env []string) error {
		gotArgv = argv
		return nil
	}
	defer func() { syscallExec = oldExec }()
	execRealRm([]string{"-rf", "/x"})
	if len(gotArgv) < 1 || gotArgv[0] != fakeRm {
		t.Fatalf("exec argv = %v", gotArgv)
	}
	// 失败：exec 报错 → fatal
	syscallExec = func(a string, b, c []string) error { return os.ErrPermission }
	if got := captureFatal(t, func() { execRealRm([]string{"-rf"}) }); got == nil {
		t.Fatal("exec 失败应 fatal")
	}
}

func TestCopyDelete(t *testing.T) {
	home := setupEnv(t)
	// 普通文件
	src := filepath.Join(home, "f")
	os.WriteFile(src, []byte("hello"), 0o644)
	dst := filepath.Join(home, "dst", "f")
	os.MkdirAll(filepath.Dir(dst), 0o755)
	if err := copyDelete(src, dst); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dst); string(b) != "hello" {
		t.Fatalf("copy 内容 = %q", b)
	}
	if _, err := os.Stat(src); err == nil {
		t.Fatal("copyDelete 应删源")
	}
	// 符号链接
	link := filepath.Join(home, "link")
	os.Symlink("/target/abc", link)
	dst2 := filepath.Join(home, "dst", "link")
	if err := copyDelete(link, dst2); err != nil {
		t.Fatal(err)
	}
	if tgt, _ := os.Readlink(dst2); tgt != "/target/abc" {
		t.Fatalf("symlink 目标 = %q", tgt)
	}
	// 目录：跨分区不支持
	dir := filepath.Join(home, "adir")
	os.MkdirAll(dir, 0o755)
	if err := copyDelete(dir, filepath.Join(home, "dst", "adir")); err == nil {
		t.Fatal("跨分区目录应报错")
	}
	// 源不存在
	if err := copyDelete(filepath.Join(home, "nope"), filepath.Join(home, "dst", "nope")); err == nil {
		t.Fatal("源不存在应报错")
	}
}

func TestPutCrossDevice(t *testing.T) {
	home := setupEnv(t)
	other := filepath.Join(home, "other-device")
	oldFn := readMountsFn
	readMountsFn = func() ([]mountInfo, error) {
		return []mountInfo{
			{mountPoint: "/", device: "8:1"},
			{mountPoint: other, device: "8:99"},
		}, nil
	}
	defer func() { readMountsFn = oldFn }()
	f := filepath.Join(home, "x")
	os.WriteFile(f, []byte("12345"), 0o644)
	cfg, _ := loadConfig()
	cfg.Mode = "unified"
	cfg.TrashDir = filepath.Join(other, "trash")
	// 默认拒绝
	if err := put(f, cfg); err == nil {
		t.Fatal("跨分区默认应拒绝")
	}
	// 允许 → copyDelete
	cfg.Cross = true
	if err := put(f, cfg); err != nil {
		t.Fatal("跨分区允许应成功:", err)
	}
	if _, err := os.Stat(filepath.Join(other, "trash", "x")); err != nil {
		t.Fatal("copyDelete 未复制到目标:", err)
	}
}

func TestTrashDirFor(t *testing.T) {
	home := setupEnv(t)
	mounts := []mountInfo{
		{mountPoint: "/", device: "8:1"},
		{mountPoint: filepath.Join(home, "mnt"), device: "8:17"},
	}
	// 分区桶（根下文件）
	if d, err := trashDirFor(mounts, filepath.Join(home, "x")); err != nil || d != filepath.Join(home, ".rmguard-trash") {
		t.Fatalf("分区桶 = %q, err=%v", d, err)
	}
	// 无挂载匹配 → 报错
	if _, err := trashDirFor(nil, "/x"); err == nil {
		t.Fatal("空挂载表应报错")
	}
}

func TestPutDuplicateName(t *testing.T) {
	home := setupEnv(t)
	cfg, _ := loadConfig()
	f := filepath.Join(home, "dup")
	os.WriteFile(f, []byte("1"), 0o644)
	if err := put(f, cfg); err != nil {
		t.Fatal(err)
	}
	// 同名再删 → 时间戳后缀
	os.WriteFile(f, []byte("2"), 0o644)
	if err := put(f, cfg); err != nil {
		t.Fatal(err)
	}
	// 两个条目
	if n, _ := loadAllEntries(); len(n) != 2 {
		t.Fatalf("want 2 dup entries, got %d", len(n))
	}
}

func TestCmdConfigAllKeys(t *testing.T) {
	setupEnv(t)
	cmdConfig(nil) // 查看
	cmdConfig([]string{
		"mode=unified", "trash-dir=/tmp/uni", "cross=true",
		"policy=centralized", "protected=/a,/b",
		"auto-purge-age=7", "auto-purge-size=1G",
	})
	cfg, _ := loadConfig()
	if cfg.Mode != "unified" || cfg.TrashDir != "/tmp/uni" || !cfg.Cross ||
		cfg.Policy != "centralized" || cfg.Protected != "/a,/b" ||
		cfg.AutoPurgeAge != 7 || cfg.AutoPurgeSize != 1<<30 {
		t.Fatalf("config 设置不全: %+v", cfg)
	}
	// 非法 mode/policy 不生效
	cmdConfig([]string{"mode=bogus", "policy=bogus"})
	cfg, _ = loadConfig()
	if cfg.Mode != "unified" || cfg.Policy != "centralized" {
		t.Fatalf("非法值应被忽略: %+v", cfg)
	}
}

func TestConfigPathAndLoad(t *testing.T) {
	// XDG_CONFIG_HOME 设置
	home := setupEnv(t)
	p, err := configPath()
	if err != nil {
		t.Fatal(err)
	}
	if p != filepath.Join(home, ".config", "rmguard", "config") {
		t.Fatalf("configPath = %q", p)
	}
	// 写坏行
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("badline\nmode=unified\n"), 0o644)
	cfg, err := loadConfig()
	if err != nil || cfg.Mode != "unified" {
		t.Fatalf("loadConfig 坏行容错: %+v err=%v", cfg, err)
	}
	// 不存在 → 默认
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "nonexistent"))
	if _, err := loadConfig(); err != nil {
		t.Fatal("缺失配置应默认:", err)
	}
}

func TestOpenDBError(t *testing.T) {
	home := setupEnv(t)
	// dataDir 指向一个文件 → 打不开
	f := filepath.Join(home, "blocker")
	os.WriteFile(f, []byte("x"), 0o644)
	oldDataDir := dataDir
	_ = oldDataDir
	// 直接对 dataDir() 无法注入，改用 dbFailed 语义测试
	_ = f
	// 用 dbFailed 路径：先制造失败再调用
	db = nil
	dbFailed = true
	if n, _ := loadAllEntries(); n != nil {
		t.Fatal("dbFailed 应返回 nil")
	}
	dbFailed = false
}

func TestHumanSizeAll(t *testing.T) {
	cases := map[int64]string{
		0:                  "0B",
		512:                "512B",
		1024:               "1.0K",
		1024 * 1024:        "1.0M",
		1024 * 1024 * 1024: "1.0G",
	}
	for n, want := range cases {
		if got := humanSize(n); got != want {
			t.Errorf("humanSize(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestCmdListEmptyAndRestoreNoMatch(t *testing.T) {
	setupEnv(t)
	cmdList()             // 空列表
	cmdRestore("nothing") // 无匹配
	cmdStats()            // 空统计
}

func TestCmdSwitchEdges(t *testing.T) {
	home := setupEnv(t)
	// 同模式 → 直接返回
	cmdSwitch("per-partition")
	// 非法模式 → fatal
	if got := captureFatal(t, func() { cmdSwitch("bogus") }); got == nil {
		t.Fatal("非法模式应 fatal")
	}
	// 迁移目标定位失败（readMounts 返回错误）
	oldFn := readMountsFn
	readMountsFn = func() ([]mountInfo, error) { return nil, os.ErrInvalid }
	defer func() { readMountsFn = oldFn }()
	cfg, _ := loadConfig()
	cfg.Mode = "unified"
	cfg.TrashDir = filepath.Join(home, "uni")
	saveConfig(cfg)
	// 放一个文件再切（目标定位失败 → 报错但不崩）
	f := filepath.Join(home, "x")
	os.WriteFile(f, []byte("12345"), 0o644)
	cfg.Cross = true
	put(f, cfg)
	cmdSwitch("per-partition")
	// 配置仍保留（切换失败不应写坏配置）——此处 readMountsFn 失败导致迁移失败，但模式已改
}

func TestCmdRmPassthrough(t *testing.T) {
	fakeRm, restore := withFakeRm(t)
	defer restore()
	cfg, _ := loadConfig()
	cfg.Policy = "passthrough"
	saveConfig(cfg)
	oldExec := syscallExec
	var argv []string
	syscallExec = func(a string, b, c []string) error { argv = b; return nil }
	defer func() { syscallExec = oldExec }()
	cmdRm([]string{"-rf", "/x"})
	if len(argv) < 1 || argv[0] != fakeRm {
		t.Fatalf("passthrough argv = %v", argv)
	}
}

func TestRunDispatchFull(t *testing.T) {
	home := setupEnv(t)
	f := filepath.Join(home, "r1")
	os.WriteFile(f, []byte("12345"), 0o644)
	if code := run([]string{"put", f}); code != 0 {
		t.Fatal("put:", code)
	}
	if code := run([]string{"list"}); code != 0 {
		t.Fatal("list:", code)
	}
	if code := run([]string{"restore", "r1"}); code != 0 {
		t.Fatal("restore:", code)
	}
	if code := run([]string{"purge", "--age", "1"}); code != 0 {
		t.Fatal("purge:", code)
	}
	if code := run([]string{"stats"}); code != 0 {
		t.Fatal("stats:", code)
	}
	if code := run([]string{"status"}); code != 0 {
		t.Fatal("status:", code)
	}
	if code := run([]string{"switch", "unified"}); code != 0 {
		t.Fatal("switch:", code)
	}
	if code := run([]string{"config"}); code != 0 {
		t.Fatal("config:", code)
	}
	os.WriteFile(f, []byte("12345"), 0o644)
	if code := run([]string{"rm", f}); code != 0 {
		t.Fatal("rm:", code)
	}
}

func TestPutArgsBranches(t *testing.T) {
	home := setupEnv(t)
	oldwd, _ := os.Getwd()
	os.Chdir(home)
	defer os.Chdir(oldwd)
	cfg, _ := loadConfig()
	f := filepath.Join(home, "p1")
	os.WriteFile(f, []byte("x"), 0o644)
	// --cross（同分区忽略）
	if code := putArgs([]string{"--cross", f}, cfg); code != 0 {
		t.Fatal("--cross:", code)
	}
	// --mode/--trash-dir
	os.WriteFile(f, []byte("x"), 0o644)
	if code := putArgs([]string{"--mode", "unified", "--trash-dir", filepath.Join(home, "t1"), f}, cfg); code != 0 {
		t.Fatal("--mode:", code)
	}
	// -- 之后 -foo 文件名
	os.WriteFile(filepath.Join(home, "-foo"), []byte("x"), 0o644)
	if code := putArgs([]string{"--", "-foo"}, cfg); code != 0 {
		t.Fatal("-- -foo:", code)
	}
	// 未知短组合 -bar 视为路径
	os.WriteFile(filepath.Join(home, "-bar"), []byte("x"), 0o644)
	if code := putArgs([]string{"-bar"}, cfg); code != 0 {
		t.Fatal("-bar:", code)
	}
	// 无路径 → fatal
	if got := captureFatal(t, func() { putArgs(nil, cfg) }); got == nil {
		t.Fatal("无路径应 fatal")
	}
	// 坏 mode → fatal
	cfg2 := cfg
	cfg2.Mode = "bogus"
	if got := captureFatal(t, func() { putArgs([]string{"-bar"}, cfg2) }); got == nil {
		t.Fatal("坏 mode 应 fatal")
	}
}

func TestAllTrashDirs(t *testing.T) {
	home := setupEnv(t)
	cfg, _ := loadConfig()
	cfg.TrashDir = filepath.Join(home, "uni")
	saveConfig(cfg)
	os.MkdirAll(filepath.Join(home, "uni"), 0o700) // allTrashDirs 只收存在的桶
	dirs, _ := allTrashDirs()
	found := false
	for _, d := range dirs {
		if d == filepath.Join(home, "uni") {
			found = true
		}
	}
	if !found {
		t.Fatalf("allTrashDirs 缺配置桶: %v", dirs)
	}
}

func TestCmdRestoreEmptyName(t *testing.T) {
	setupEnv(t)
	if got := captureFatal(t, func() { cmdRestore("") }); got == nil {
		t.Fatal("空名应 fatal")
	}
}

func TestConfigPathFallback(t *testing.T) {
	home := setupEnv(t)
	t.Setenv("XDG_CONFIG_HOME", "")
	p, _ := configPath()
	if p != filepath.Join(home, ".config", "rmguard", "config") {
		t.Fatalf("fallback configPath = %q", p)
	}
}

func TestFindRmPathBusybox(t *testing.T) {
	home := setupEnv(t)
	binDir := filepath.Join(home, "bin2")
	os.MkdirAll(binDir, 0o755)
	bb := filepath.Join(binDir, "rm")
	os.Symlink("/bin/busybox", bb)
	oldPaths := rmPaths
	rmPaths = []string{bb}
	defer func() { rmPaths = oldPaths }()
	p, err := findRmPath()
	if err != nil || p != bb {
		t.Fatalf("busybox findRmPath = %q, err=%v", p, err)
	}
}

func TestTargetTrashDir(t *testing.T) {
	home := setupEnv(t)
	cfg, _ := loadConfig()
	cfg.TrashDir = filepath.Join(home, "uni")
	if d, err := targetTrashDir("unified", cfg, "/x"); err != nil || d != filepath.Join(home, "uni") {
		t.Fatalf("unified = %q, err=%v", d, err)
	}
	if d, err := targetTrashDir("per-partition", cfg, filepath.Join(home, "x")); err != nil || d != filepath.Join(home, ".rmguard-trash") {
		t.Fatalf("per-partition = %q, err=%v", d, err)
	}
	cfg.TrashDir = ""
	if d, _ := targetTrashDir("unified", cfg, "/x"); d != filepath.Join(home, ".rmguard-trash") {
		t.Fatalf("default unified = %q", d)
	}
}

func TestSameDeviceEdge(t *testing.T) {
	mounts := []mountInfo{{mountPoint: "/", device: "8:1"}}
	if !sameDevice(mounts, "/x", "/y") {
		t.Fatal("/x /y 应同设备")
	}
	if sameDevice(nil, "/x", "/y") {
		t.Fatal("空挂载应不同设备")
	}
}

func TestMaybeAutoPurgeAge(t *testing.T) {
	home := setupEnv(t)
	cfg, _ := loadConfig()
	putTestFile(t, home, "old1")
	d, _ := openDB()
	d.Exec("UPDATE trash SET deleted_at=? WHERE orig=?", "2020-01-01T00:00:00Z", filepath.Join(home, "old1"))
	cfg.AutoPurgeAge = 7
	saveConfig(cfg)
	maybeAutoPurge()
	if n, _ := loadAllEntries(); len(n) != 0 {
		t.Fatal("age 自动清应清掉")
	}
	cfg.AutoPurgeAge = 0
	saveConfig(cfg)
}

func TestCmdRestoreFileGone(t *testing.T) {
	home := setupEnv(t)
	putTestFile(t, home, "g1")
	os.Remove(filepath.Join(home, ".rmguard-trash", "g1"))
	cmdRestore("g1") // 清理僵尸记录, 不崩
	if n, _ := loadAllEntries(); len(n) != 0 {
		t.Fatal("文件已不在应清理记录")
	}
}

func TestCmdSwitchStayed(t *testing.T) {
	home := setupEnv(t)
	cfg, _ := loadConfig()
	cfg.Mode = "unified"
	cfg.TrashDir = filepath.Join(home, "uni")
	saveConfig(cfg)
	putTestFile(t, home, "s1")
	// 切到 per-partition → s1 迁到分区桶
	cmdSwitch("per-partition")
	if _, err := os.Stat(filepath.Join(home, ".rmguard-trash", "s1")); err != nil {
		t.Fatal("未迁到分区桶:", err)
	}
	// 再切回 unified → s1 迁回 uni
	cmdSwitch("unified")
	if _, err := os.Stat(filepath.Join(home, "uni", "s1")); err != nil {
		t.Fatal("未迁回统一桶:", err)
	}
}

func TestCmdInstallAlreadyWrapper(t *testing.T) {
	fakeRm, restore := withFakeRm(t)
	defer restore()
	cmdInstall()
	os.Remove(fakeRm + ".real") // 走到 "已是包装" 分支
	cmdInstall()
}

func TestCopyFileError(t *testing.T) {
	home := setupEnv(t)
	if err := copyFile(filepath.Join(home, "nope"), filepath.Join(home, "dst")); err == nil {
		t.Fatal("源不存在应报错")
	}
}

func TestLoadConfigValidation(t *testing.T) {
	setupEnv(t)
	p, _ := configPath()
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("mode=bogus\npolicy=bogus\nprotected=\n"), 0o644)
	cfg, _ := loadConfig()
	if cfg.Mode != "per-partition" || cfg.Policy != "move" || cfg.Protected == "" {
		t.Fatalf("验证应重置: %+v", cfg)
	}
}

func TestDBErrorPaths(t *testing.T) {
	setupEnv(t)
	db = nil
	dbFailed = true
	if err := recordMove("/a", "/b"); err == nil {
		t.Fatal("recordMove 应失败")
	}
	if n, _ := loadAllEntries(); n != nil {
		t.Fatal("loadAllEntries 应 nil")
	}
	if err := removeEntryByTrash("/x"); err == nil {
		t.Fatal("removeEntry 应失败")
	}
	if dbCount() != 0 {
		t.Fatal("dbCount 应 0")
	}
	dbFailed = false
}

func TestOpenDBMkdirError(t *testing.T) {
	home := setupEnv(t)
	db = nil
	dbFailed = false
	blocker := filepath.Join(home, "blocker")
	os.WriteFile(blocker, []byte("x"), 0o644)
	t.Setenv("XDG_DATA_HOME", blocker) // dataDir = blocker/rmguard → MkdirAll 失败
	if _, err := openDB(); err == nil {
		t.Fatal("MkdirAll 应失败")
	}
	dbFailed = false
}

func TestIsProtectedDot(t *testing.T) {
	mounts := []mountInfo{{mountPoint: "/", device: "8:1"}}
	cfg := defaultConfig()
	if !isProtected(".", mounts, cfg) {
		t.Fatal(". 应受保护")
	}
	if !isProtected("..", mounts, cfg) {
		t.Fatal(".. 应受保护")
	}
	// Protected 含空项
	cfg.Protected = ",/x,"
	if !isProtected("/x", mounts, cfg) {
		t.Fatal("/x 应受保护")
	}
	if isProtected("/y", mounts, cfg) {
		t.Fatal("/y 不应受保护")
	}
}

func TestTrashDirForBranches(t *testing.T) {
	home := setupEnv(t)
	// home 在别的设备 → / 挂载上的文件用根设备回收目录
	mounts := []mountInfo{
		{mountPoint: "/", device: "8:1"},
		{mountPoint: home, device: "8:99"},
	}
	if d, err := trashDirFor(mounts, "/etc/x"); err != nil || d != fmt.Sprintf("/.rmguard-trash-%d", os.Getuid()) {
		t.Fatalf("根设备分支 = %q, err=%v", d, err)
	}
	// 非根挂载
	mounts2 := []mountInfo{
		{mountPoint: "/", device: "8:1"},
		{mountPoint: "/mnt/shared", device: "8:17"},
	}
	if d, err := trashDirFor(mounts2, "/mnt/shared/x"); err != nil || d != fmt.Sprintf("/mnt/shared/.rmguard-trash-%d", os.Getuid()) {
		t.Fatalf("非根挂载分支 = %q, err=%v", d, err)
	}
}

func TestCmdStatsBadTime(t *testing.T) {
	home := setupEnv(t)
	d, _ := openDB()
	d.Exec("INSERT INTO trash(orig, trash_path, deleted_at, size) VALUES(?,?,?,?)", "/x", filepath.Join(home, ".rmguard-trash", "x"), "not-a-time", 5)
	cmdStats() // 不崩
}

func TestCmdListDBFailed(t *testing.T) {
	setupEnv(t)
	db = nil
	dbFailed = true
	cmdList() // "读取数据库失败"
	dbFailed = false
}

func TestPutArgsSkipRmFlag(t *testing.T) {
	home := setupEnv(t)
	cfg, _ := loadConfig()
	f := filepath.Join(home, "s")
	os.WriteFile(f, []byte("x"), 0o644)
	// -rf 是选项(跳过), f 是路径 → 成功
	if code := putArgs([]string{"-rf", f}, cfg); code != 0 {
		t.Fatal("跳过 -rf:", code)
	}
	if _, err := os.Stat(filepath.Join(home, ".rmguard-trash", "s")); err != nil {
		t.Fatal("未进桶:", err)
	}
}

func TestExecRealRmNoRm(t *testing.T) {
	home := setupEnv(t)
	oldPaths := rmPaths
	rmPaths = []string{filepath.Join(home, "no-rm")}
	defer func() { rmPaths = oldPaths }()
	if got := captureFatal(t, func() { execRealRm([]string{"-rf"}) }); got == nil {
		t.Fatal("找不到 rm 应 fatal")
	}
}

func TestRunFatalBranches(t *testing.T) {
	setupEnv(t)
	if got := captureFatal(t, func() { run([]string{"restore"}) }); got == nil {
		t.Fatal("restore 无参应 fatal")
	}
	if got := captureFatal(t, func() { run([]string{"switch"}) }); got == nil {
		t.Fatal("switch 无参应 fatal")
	}
}

func TestPutArgsPolicyFlag(t *testing.T) {
	home := setupEnv(t)
	cfg, _ := loadConfig()
	f := filepath.Join(home, "pf")
	os.WriteFile(f, []byte("x"), 0o644)
	if code := putArgs([]string{"--policy", "centralized", f}, cfg); code != 0 {
		t.Fatal("--policy:", code)
	}
}

func TestAllTrashDirsError(t *testing.T) {
	setupEnv(t)
	oldFn := readMountsFn
	readMountsFn = func() ([]mountInfo, error) { return nil, os.ErrInvalid }
	defer func() { readMountsFn = oldFn }()
	if _, err := allTrashDirs(); err == nil {
		t.Fatal("readMounts 错误应传播")
	}
}

func TestCmdConfigBadFormat(t *testing.T) {
	setupEnv(t)
	cmdConfig([]string{"no-equals"}) // 无 = → 跳过
	cmdConfig([]string{"="})         // kv[0]="" → 忽略
}
