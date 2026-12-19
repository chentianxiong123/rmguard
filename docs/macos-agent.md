# macOS 适配研究 + agent rm 拦截分析（2026-12-19）

> 记录：macOS 上实测 rmguard 劫持 agent 的 `rm` 的结论。设备：macOS 15.8.1（x86_64，Intel），`/bin/rm` 119216 bytes（root:wheel）。

## 0. 背景

rmguard 定位：**防 agent 习惯性 `rm` 误删**（不是防人/防敌）。目标：agent（DSH/omp/codex/pi 等）的 `rm` 走回收站。macOS 实测发现平台特殊性，记录方案与边界。

## 1. macOS 的硬障碍：SIP 保护系统 `/bin/rm`

```sh
rmguard install --target rm
# ✗ [rm] 改名备份失败: rename /bin/rm /bin/rm.real: read-only file system
```

- macOS `/bin/rm` 是 **SIP 保护系统文件**（sudo 也改不了）——**不能像 Linux/Termux 改名劫持**。
- 结论：**不碰 `/bin/rm`**（SIP 安全），改走**用户 PATH 包装**。

## 2. 统一方法：PATH 包装（不每家适配）

```
/usr/local/bin/rm 包装（薄壳：exec rmguard rm "$@"）
/usr/local/bin/rmguard（darwin 二进制）
```

`rm` 解析（bash 按 PATH 找第一个 rm）：**/usr/local/bin 排最前 → 包装优先**。系统 `rm` 派 agent 全走包装。

### macOS PATH 的 3 条线（GUI/TUI/CLI/SSH 各自独立，必须都配）

| 会话层 | 配置 | 效果 |
|---|---|---|
| **SSH 会话**（非交互，sshd 编译 PATH）| sshd_config `SetEnv PATH=/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin` | `rm` = `/usr/local/bin/rm` ✅ |
| **Terminal / 登录 shell** | `/etc/paths.d/rmguard`（/usr/local/bin）| `rm` = `/usr/local/bin/rm` ✅ |
| **GUI app**（Finder/Dock 起，launchd）| `launchctl setenv PATH ...` + LaunchDaemon `/Library/LaunchDaemons/com.a1.setenv-path.plist`（开机持久）| `getenv PATH` 含 /usr/local/bin ✅ |

**为什么 3 层**：macOS 的 PATH 就这 3 条线（sshd 编译 PATH / 登录 shell / launchd 环境），互不继承——GUI/TUI/CLI/SSH 都有人用，**每条线都要配**，这是平台机制不是堆叠。

## 3. agent 的 `rm` 用什么（gh 查仓库 + 实测）

| agent | 实现 | `rm` 用什么 | PATH 包装拦？ |
|---|---|---|---|
| **DSH** | bash 工具 | 系统 `rm`（走 PATH）| ✅ |
| **codex**（`openai/codex`）| Rust（`codex-rs/app-server/src/command_exec.rs`）| 系统 shell（exec 跑 bash）| ✅ |
| **pi**（`@earendil-works/pi-coding-agent`）| node（无 uutils/omp_vfs——非 Rust omp）| 系统 shell（node 调 bash，推断）| ✅ |
| **omp**（`can1357/oh-my-pi`）| **Rust**（`crates/builtins/src/rm.rs`）| **内置 Rust rm**（uutils coreutils 0.8.0 移植，`omp_vfs` 删除——**不调系统 rm**）| ❌ **拦不住** |

**关键**：omp 的 `rm` 是**内置 Rust 工具**（`type rm = shell builtin`——不走 shell 外部命令），物理上不调 `/bin/rm`/PATH——**PATH 包装对 omp 无效**。

## 4. 验证（macOS 实测）

- ✅ 登录 shell + SSH 会话 `command -v rm` = `/usr/local/bin/rm`（PATH 包装优先）。
- ✅ `rm ~/test.txt` → `✓ -> 回收站 (per-partition)`（`~/.rmguard-trash/`，原处删除）。
- ✅ codex/pi/DSH（系统 rm 派）——包装拦（实测/仓库确认）。
- ❌ omp 跑 `rm`（内置 Rust）——**真删**（回收站无条目，`rmguard list` 无）。

## 4.5 补丁 Python 删除（① sitecustomize，已装 ✅）

macOS python3（系统 `/usr/bin/python3`，Xcode 3.9）加载**系统 site-packages** 的 `sitecustomize.py`
（`/Library/Python/3.9/site-packages/sitecustomize.py`，复用 rmguard Windows 的 `pySiteCustomize` 逻辑）：
`os.remove/os.unlink/os.rmdir/shutil.rmtree/pathlib.Path.unlink/rmdir` → `rmguard rm`（回收站）。

实测（2026-12-19）：
| python 删除 | 结果 | 原处 | 回收站 |
|---|---|---|---|
| `os.remove` | `✓ -> 回收站 (per-partition)` | 没了 | ✅ 1 条 |
| `shutil.rmtree` | `✓ -> 回收站` | 没了 | ✅ 1 条 |
| `pathlib.Path.unlink` | `✓ -> 回收站` | 没了 | ✅ 1 条 |

**无感**：路径消失、不报错、可还原（`rmguard restore`）。**缺口**：C 扩展（numpy 走 libc）、`python -S`/隔离 venv、
shell 子进程（`subprocess.run(["rm"])` 归 rmguard 劫持 `rm`）。

### 4.5.1 Linux ①（debian3 ARM，已装并还原 ✅）

Linux 同样用 ① sitecustomize 补全 python 删除。`huawei-debian3`（**ARM：Cortex-A53**）实测，两个踩坑：

1. **架构**：本机编译的 `GOARCH=amd64` 二进制装到 ARM 设备 → `Illegal instruction`（SIGILL，退出码 132）——
   **必须交叉编译 `GOOS=linux GOARCH=arm64`**。
2. **sitecustomize 加载位置**：Debian 的 python3 从 **`/usr/lib/python3.13/sitecustomize.py`** 加载（**不是** dist-packages）——
   装到 `/usr/lib/python3.13/sitecustomize.py`（覆盖系统 apport sitecustomize，补丁 os.remove 生效）。

实测（debian3）：`os.remove` / `shutil.rmtree` / `pathlib.Path.unlink` 全 `✓ -> 回收站`（rmguard arm64 + 包装 + sitecustomize）。

## 5. 局限（PATH 包装的本质边界）

| 绕过方式 | 说明 |
|---|---|
| `sudo rm` | 主动提权绕过用户态一切配置——**设计如此**，PATH 层物理拦不住（不拦才对）|
| 绝对路径 `/bin/rm` | SIP 原样（脚本写死路径）——绕过 |
| `find -delete` / `unlink(2)` / 语言 API | 不用 shell `rm`——绕过 |
| **omp（Rust 内置 rm）** | 不调系统 rm——绕过（唯一拦不住的 agent）|
| 已启动 agent 进程 PATH | SetEnv/launchd 前启动的进程 PATH 旧——**要重启 agent** |

## 6. 结论

- **macOS 方案**：PATH 包装（`/usr/local/bin/rm` + 3 条 PATH 线）——统一拦**系统 rm 派 agent**（DSH/codex/pi）。
- **omp 特例**：Rust 内置 rm（uutils coreutils 移植）——**PATH 包装拦不住**（改 omp 源码/换删除方式才可拦）。
- **定位**：防手滑/agent 习惯性 `rm`（非 sudo 场景）；sudo/主动绕过/内置实现是**物理边界**。
