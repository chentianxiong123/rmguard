# TODO: 制裁 Python 删除 API（防 agent 用 python 删文件）

> 起因：agent 用 Python（`os.remove`/`shutil.rmtree` 等）删了文件，气炸。要求**制裁 Python 删除 API**，
> 且 **agent 必须无感**（agent 不知道被拦了，也不能"自觉"配合——要默认全局生效，不是 opt-in wrapper）。

## 目标

让 agent 调 Python 删除 API 时：文件不真删 → 进 rmguard 回收站（用 rmguard **既有** `policy=move`，
无感可还原）。**不依赖 agent/调度器用某个 wrapper**（已否决 opt-in）。

> 注：曾有「refuse（拒绝删除）模式」的想法，但 rmguard **没有** `refuse` 这个策略概念
> （policy 只有 move/passthrough/centralized）。**不造新概念**；如需「拒绝」行为，先问用户再引入。

## 机制（已验证 demo）

`sitecustomize.py` 是 Python 启动时自动加载的模块（site 模块导入），在用户代码前替换删除 API：

```
os.remove / os.unlink / os.rmdir / os.removedirs
shutil.rmtree / pathlib.Path.unlink / pathlib.Path.rmdir
os.truncate(0)  # 清空
```

替换函数统一 `_guard(path, api)`：**`os.rename` 到回收站**（原子，不 unlink）→ 调用 `rmguard put`（复用
挂载/保护/DB/restore 全套），或 `refuse` 直接抛 `PermissionError`。

**已用真实 python3 跑通**（/tmp/pydemo，两种模式）：
- `trash`：`os.remove`/`shutil.rmtree`/`Path.unlink` 从 agent 视角"删"了（路径消失、不报错），
  文件实际进 `trash/`，可还原。
- `refuse`：`PermissionError`，文件纹丝不动。

## 部署档位（二选一或都上）

- **① 系统 site-packages**：`sitecustomize.py` 放进 `site.getsitepackages()`，**机器上每个 python3 自动加载**，
  无需 wrapper/env。覆盖 99% agent python。
- **② 全局 LD_PRELOAD**（可选，兜底）：写 C `so` 拦 `unlink/rmdir/rename`，`/etc/environment` 设
  `LD_PRELOAD`——连 `python -S`、Node/Go/shell `rm -rf` 都拦，进程级无感。真·无感，但要写 C。

## 无感硬约束（agent 视角必须跟没拦时一样）

1. 删完路径消失（rename 原子）；返回 `None` 不报错。
2. 异常语义保真：不存在→`FileNotFoundError`；删目录→`IsADirectoryError`；`rmdir` 非空→`ENOTEMPTY`。
3. 无输出（`subprocess.run(..., capture_output=True)` 吞掉）。
4. 不明显变慢（每删 ~1-3ms 子进程；批量删 1000≈1-3s；可选 v2 批量通道 `rmguard put-batch`）。
5. 跨分区：`rmguard put` 默认拒绝→agent 会发现。**一律传 `--cross`**（同分区无副作用，跨区退拷贝+删）。
6. 临时区（`tempfile.gettempdir()`）排除，避免回收站被临时文件灌满。
7. rmguard 缺失：启动 fail-fast（别让 agent 跑一半才发现）。

## 有意非透明（安全边界，不该隐藏）

- 受保护路径（`/`、挂载点、`protected` 列表）**必须拒绝**——agent 本就不该删那里，拒绝是设计意图。

## 已知缺口（诚实）

| 缺口 | 原因 | 堵法 |
|---|---|---|
| `open(f,'w')`/`f.truncate(0)` 清空 | patch `builtins.open` 波及一切文件打开，风险高 | 默认不 patch；只 patch `os.truncate`；`open('w')` 另议 |
| C 扩展（numpy/pandas/sqlite3 走 libc） | 不经过 Python `os` 模块 | Python 层拦不到 → 靠 LD_PRELOAD/隔离 |
| shell 子进程（`subprocess.run(["rm","-rf"])`） | 另一进程 | 归 rmguard 劫持 `rm`；`find -delete`/`git clean` 靠隔离 |
| `python -S` / 隔离 venv | 关 site / 不含系统 site-packages | 靠 LD_PRELOAD/隔离 |

## 集成进 rmguard（做在一起）

- `py/sitecustomize.py` + **`go:embed`** 嵌进二进制（单文件分发）。
- 新子命令：`rmguard py-intercept install|status|uninstall`（装/卸到系统 site-packages）。
- 测试：无感验证（agent 脚本删一堆，断言 agent 侧 `exists`/异常/返回值与没拦一致，`rmguard list` 能看到进桶）。

## 决策待定

- [ ] 部署档位：只上 ① 还是 ①+②（LD_PRELOAD）？（Windows 已用 ① 落地；Unix 仍待定）

## 已落地（用户批准）

- [x] **`refuse`（拒绝删除）**：新 `policy` 值——删除请求**直接拒绝**（文件不动、报错、非零退出），
      hook 据此抛错/拒绝（PowerShell `throw`、Python `PermissionError`、Git Bash 传播退出码）。

---

## Windows 支持（已实现并验证 ✅）

> 用户要求：Windows 上拦截 agent 删除，且**目标可选择**（powershell / python / gitbash / 其他）。
> 用户定调：Windows agent 没有统一 bash——Codex/Gemini 原生默认 PowerShell；Claude Code 有 Git Bash
> 时用 Git Bash。**处理 gitbash + powershell 即可**，python 按需。

### 目标模型（`--target`）

```
rmguard install   [--target gitbash,powershell,python]   # 可多选/逗号
rmguard uninstall [--target ...]
config targets=gitbash,powershell,python                 # 配置文件持久化
```

- 目标合法：`rm`（Unix）/ `gitbash` / `powershell` / `python`。
- 默认（`--target` 空 + config 空）：Unix=`rm`，Windows=`gitbash,powershell,python`。
- 解析优先级：`--target` 显式 → `config targets` → 平台默认。
- 空目标非法：报错列出可用目标。

### 三个 hook（全部可逆，uninstall 逐字节还原）

| 目标 | 机制 | 位置 |
|---|---|---|
| gitbash | `rm` 包装（PATH 首位）+ **一步到位 hook**（替换 `usr\bin\rm.exe` 本体）| `~/.local/bin/rm` + `C:\Program Files\Git\usr\bin\rm.exe` |
| powershell | 覆写 `Remove-Item`（$PROFILE）+ **一步到位 hook**（替换 pwsh.exe 本体，拦 `-NoProfile`）| `$PROFILE` + `Program Files\PowerShell\7\pwsh.exe` |
| python | `sitecustomize.py` 补丁 | `Lib\site-packages\sitecustomize.py` |

- 三个 hook 都 funnel 到 `rmguard rm <paths>`（策略引擎：move=移桶 / passthrough=透传 / centralized）。
- `rmguard.exe` 复制到 `~/.local/bin/rmguard.exe`；无任何 hook 时 uninstall 自动清理。
- **不劫持**用户自装 busybox（`C:\Users\a1\tools\w64devkit`）——那是用户自己的工具，不是 agent 的。

### 关键实现点

- `syscall.Exec` 在 Windows 是 **stub**（返回 EWINDOWS）→ `exec_real_windows.go` 用 `os/exec` 启动真 rm。
- Windows 无 rm 可劫持：`rmguard rm` 透传找 Git Bash rm（`C:\Program Files\Git\usr\bin\rm.exe`）。
- 挂载点降级（mount_other.go）：Windows 单卷假设，`findMount` 匹配盘符路径（`C:\...`），
  回收站 `~/.rmguard-trash`，跨卷由 rename EXDEV 兜底（不静默丢数据）。
- PowerShell hook 必须显式声明 `-Force/-Recurse/-Confirm/-WhatIf`（`[CmdletBinding()]` 只自动带公共参数），
  否则用户 `Remove-Item x -Force` 报"找不到参数 Force"。
- **DSH（DeepSeek Harness）源码实测：pwsh 工具 = `pwshPath -NoLogo -NoProfile -NonInteractive -Command`**
  （`dsh-pwsh-local/lib/index.js`，绝对路径优先：`Program Files\PowerShell\7\pwsh.exe` → PATH → 5.1）。
  → `$PROFILE` 覆写对 DSH **无效**（`-NoProfile` 禁 profile + 绝对路径不查 PATH）。
  → **一步到位 hook**：改名原体 `.real` + 原位放 rmguard 副本（argv[0]=pwsh.exe → 注入 hook → 转发 `.real`），
  拦所有含 `-NoProfile` 的调用（实测 `pwsh -NoProfile` 拦截 ✅，卸载还原 ✅）。

### 验证结果（win11 实测，2026-12-18）

| 目标 | 验证 | 结果 |
|---|---|---|
| gitbash | cmd 的 `rm`（PATH 命中包装）| ✅ 进回收站 `~/.rmguard-trash`，restore 还原成功 |
| gitbash | **Git Bash 自带 `rm`（usr\bin\rm.exe）** | ⚠️ 绕过包装（2026-12-19 确认，真删）→ 一步到位 hook 已修复 |
| powershell | `Remove-Item -Force` / `rm -Force` | ✅ 都进回收站（函数覆写命中） |
| python | `os.remove` / `shutil.rmtree` / `Path.unlink` | ✅ 都进回收站 |

- `rmguard status`：三目标显示"已劫持 ✓"。
- `rmguard uninstall`：hook 全移除，`which rm` 回 `/usr/bin/rm`，`Get-Command Remove-Item` 回 `Cmdlet`。
- 全测试通过（单测/集成），Linux+Windows 交叉编译通过。

### Git Bash 漏洞与一步到位 hook（实测确认，2026-12-19）

- **`omp`（`@oh-my-pi/pi-coding-agent` v18.8.6，npm 全局）在 win11 用 Git Bash 执行命令**
  （`pi-utils/procmgr.ts` `resolveWindowsShell()`：首个候选 `C:\Program Files\Git\bin\bash.exe`；
  `cmd.exe` 只是无 bash 兜底）。
- **漏洞**：Git Bash 启动把自带 `/usr/bin` 前置到 PATH，`~/.local/bin/rm` 包装排后面
  → 现有 gitbash 包装对 Git Bash 的 `rm` **无效**（`rm` 走自带 `usr\bin\rm.exe`，绕过 rmguard；
  实测 `rm 文件` 真删，trash 空）。
- **修复**：一步到位 hook 替换 `usr\bin\rm.exe`（改名 `.real` + 原位放 rmguard 副本），
  rmguard.exe 被当 `rm.exe`（argv[0] 基名 rm.exe）→ `cmdRm` 策略引擎，转发真 `rm.exe(.real)`。
  实测 Git Bash `rm`：refuse 拒绝 ✅ + move 进桶 ✅ + 卸载还原 ✅。
- **用户定调（2026-12-19）**：以后全走这种 hook（替换本体、改名 `.real` + 原位包装），
  要管理员就申请。Windows 的 gitbash / powershell 均已是这种模式。

### Termux/Android 支持（实测确认，2026-12-19）

- **Termux（Android aarch64）**：`rm` 是符号链接 `$PREFIX/bin/rm -> coreutils`（coreutils 多调用），
  无 `/usr/bin/rm`；`PREFIX=/data/data/com.termux/files/usr`。
- 支持要点：
  - `rmPaths` 加 `$PREFIX/bin/rm`；`installBinDir` 用 `$PREFIX/bin`（用户可写）。
  - `readMounts` 失败（Android `/proc/self/mountinfo` 受限）→ 单卷降级（`fallbackMounts`，EXDEV 兜底）。
  - per-partition 桶建在挂载点根（`/data`）不可写 → 降级用户 home 桶（`~/.rmguard-trash`）。
  - `realRmArgv` 处理 coreutils 多调用（`rm.real` argv[0] 认不了 applet → 显式 `coreutils rm`）。
- 实测（`huawei-phone3`）：install → `rm` 进桶 ✅ → uninstall 还原 `rm->coreutils` ✅ → 手机清理干净。

### 待实测

- **macOS**：rmguard 的 `!linux` 路径基本可用（`/bin/rm`、`mount_other` 单卷降级、`syscall.Exec`），
  尚未实测（macOS 回收站/挂载/EXDEV）。

### 剩余缺口 / 已知限制

- [x] `-NoProfile` 的 PowerShell 调用：一步到位 hook（替换 pwsh.exe 本体）已拦（实测 ✅）。
- [x] uninstall 对「未装目标」报错（幂等性）：已修（`e12a469`，未装目标跳过不 fatal）。
- [ ] Unix LD_PRELOAD 兜底（连 `python -S`/shell 子进程都拦）——仍待用户定
  （我**不建议**：依赖 `LD_PRELOAD`，跨发行版兼容性差、维护成本高、agent 环境不确定）。

### 维护注意

- **Git for Windows / PS7 更新会覆盖 hook**（`usr\bin\rm.exe` / `pwsh.exe` 被还原成原体，`.real` 残留）。
  → `rmguard status` 会检测；被覆盖后重跑 `rmguard install --target ...` 重装即可。
- hook 需要管理员（Program Files 写权限）：非管理员环境 install 报「改名失败（需管理员）」。
- 卸载前先 `rmguard uninstall`（逐字节还原 `.real`），再动系统；直接重装系统会丢 `.real` 备份。
