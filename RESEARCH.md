# rmguard — 保守研究报告（防 rm 误删 · 同分区回收站）

> 状态：**研究阶段，未实现、未安装任何东西**
> 项目：`rmguard`（载体：清空后的 mi-cli 仓库，`/home/a1/rmguard`）
> 日期：2026-12-17

---

## 0. 项目一句话

`rmguard` = 拦截 `rm`，把删除重定向到**同分区回收站**（`mv`=原子 `rename`，瞬间、零拷贝、可还原），并保证**原 `rm` 只改名备份、永不损坏、随时还原**。

## 1. 最高优先级原则：原 rm 无损害还原（用户强调）

> **对原来的 rm 一定要：仅仅改名、备份，不要让它死了不能恢复。**

### 核心：备份 = 只改名（rename），不复制不删除

```
安装:
  1. mv /usr/bin/rm  /usr/bin/rm.real     ← 只改名(原子, 可逆), 原 rm 永在 rm.real
  2. 放包装到 /usr/bin/rm                  ← 拦截 rm 的入口
卸载/还原:
  1. rm /usr/bin/rm                        ← 只删包装(需校验是 rmguard 的包装)
  2. mv /usr/bin/rm.real /usr/bin/rm      ← 改名还原, 原 rm 回来
```

**为什么"只改名"是无损的：**
- `rename()` 同一文件系统内**原子、零拷贝、不销毁原数据**。
- 原 `rm` 二进制**始终完整存在**于 `/usr/bin/rm.real`，任何时刻都能 `mv` 改回来。
- 从不执行 `rm /usr/bin/rm`（那才是"杀死原 rm"），从不覆盖。

### 包装调用真删 = 走 `rm.real`（不是重新造一个 rm）

```
包装(/usr/bin/rm):
  收到 rm 调用
  ├─ 若是 rmguard 的"真删"请求(rmguard purge / RMGUARD_REAL=1) → exec /usr/bin/rm.real "$@"
  └─ 否则(普通删除) → 移到同分区回收站(rmguard put "$@")
```

- 真删走 `/usr/bin/rm.real`（原二进制），**包装不自己实现删除逻辑**——原 rm 是唯一真删入口。
- 这样即使 rm.real 被误动，也还有"改名还原"这条退路。

## 2. 本机 rm 实测（研究依据）

| 项 | 值 |
|---|---|
| `which rm` | `/usr/bin/rm` |
| `/bin/rm` | usrmerge → `/usr/bin/rm`（`/bin` 是符号链接到 `/usr/bin`） |
| `/usr/bin/rm` | ELF 64-bit PIE, glibc 动态链接, 76232B, **非 busybox** |
| 平台 | Debian/Ubuntu usrmerge 布局 |

**含义**：改 `/usr/bin/rm` 一处，`/bin/rm` 自动跟着走（usrmerge）。备份/还原只动 `/usr/bin/rm`。

## 3. 同分区回收站（承接早期 DESIGN.md 洞察）

- 对目标文件用 `stat -f`/`findmnt` 找其**挂载点**，在**同一文件系统**上建回收目录（如 `<挂载点>/.rmguard-trash-<uid>/`；home 用 `~/.rmguard-trash/`）。
- 同分区 `rename` = O(1) 原子、零拷贝、零额外空间。
- **绝不跨分区降级**（找不到同分区位置就拒绝，不做慢速拷贝）。
- 边车元数据：`{原路径, 删除时间, 大小}`（小 SQLite 或 `.trashinfo`）→ `list/restore/purge/status`。
- 重名自动加时间戳，不覆盖。

## 4. 安装序列（保守，避免"rm 缺失窗口"）

```
1. 校验: /usr/bin/rm 是原二进制(非包装) — 防重复安装
2. 生成包装脚本 /tmp/rmguard-wrapper (内容见 §5)
3. mv /usr/bin/rm /usr/bin/rm.real      ← 改名备份
4. install -m755 /tmp/rmguard-wrapper /usr/bin/rm   ← 立即补位
   (步骤3→4 窗口极小; 即使崩溃, rm.real 仍在, 可 mv 回 /usr/bin/rm 还原)
5. 校验: rm --version 走的是包装, rm.real --version 是原版
```

## 5. 包装逻辑（伪代码）

```bash
#!/bin/sh
# /usr/bin/rm — rmguard 包装
REAL=/usr/bin/rm.real
# rmguard 自己的"真删"入口: rmguard purge 调 $REAL; 或环境变量强制
if [ "${RMGUARD_REAL:-0}" = "1" ]; then exec "$REAL" "$@"; fi
# 普通删除 → 同分区回收站 (rmguard put)
exec rmguard put "$@"
```

- `rmguard purge <路径>` → `RMGUARD_REAL=1 rm -rf <路径>` → 走 `$REAL` 真删。
- 其它一切 `rm` → `rmguard put` → 回收站。

## 6. 卸载/还原序列（无损害还原的证明）

```
1. 校验 /usr/bin/rm 是 rmguard 包装(不是原 rm) — 防误删
2. rm /usr/bin/rm                          ← 只删包装
3. mv /usr/bin/rm.real /usr/bin/rm        ← 原 rm 改名还原(原样, 一个字节没动)
4. 校验: rm --version 恢复原版
```

## 7. 测试策略（关键：不碰线上系统）

- **在容器/VM/`proot` 里测**，绝不在本机 `/usr/bin/rm` 上直接装（会真改系统）。
  - `docker run --rm debian` 或 `systemd-nspawn` 或 `proot -R /`。
- 测试用例：
  1. 安装后 `rm x` → 文件进回收站，`rmguard list` 可见。
  2. `rmguard restore` → 文件原样回来。
  3. `rmguard purge` → 真删（走 `rm.real`），文件确实没了。
  4. `rm.real` 始终存在；`rmguard uninstall` → `/usr/bin/rm` 与原版**逐字节一致**（`sha256sum` 对比）。
  5. 跨分区文件 → 拒绝（不拷贝）。
- **金标准**：装前后 `sha256sum /usr/bin/rm.real` 与原始 `rm` 一致，卸装后 `sha256sum /usr/bin/rm` 等于原版哈希。

## 8. 风险与边界（诚实）

- **usrmerge**：只动 `/usr/bin/rm`；`/bin/rm` 自动跟随。
- **包管理器升级 rm**（coreutils 更新）会**覆盖包装**——`rmguard status` 应检测 `/usr/bin/rm` 是否仍是包装，被覆盖则报警并自动重装（或提示）。
- **`rm.real` 被 coreutils 升级覆盖**：备份名用 `.rmguard-rm-<uid>` 且在升级后校验；若 `rm.real` 变了但仍是原版核心工具，可接受；若丢了 → 报错提示重新备份。
- **静态/动态链接**：本机 glibc 动态，`rm.real` 依赖 glibc（正常，不额外处理）。
- **只拦 shell `rm`**：Python `shutil.rmtree`/`unlink()` 绕过（研究已知）——靠**授权纪律**兜底，不靠 rmguard。
- **堆积**：只拦 `rm`（非 unlink），系统内部删除绕过；配合 `purge` 控制。

## 9. 结论

- **核心可行**：`mv` 改名备份 = 无损害、可还原（原 rm 永在 `rm.real`，卸装改名回来逐字节一致）。
- **先做**：同分区回收站（`put/list/restore/purge/status`）+ 包装 + 卸载还原。
- **先不做**：FUSE、Windows 分支、TUI（研究已知不值得/可选）。
- **测试容器里跑**，本机不装。

---

## 10. 权限与元数据（实证结论）

- **同分区 `rename` 不改权限/属主/时间戳/ACL**——纯目录项操作。实证：目录 750/700、文件 640 在 put→restore 后**逐字节权限保留**。
- **跨分区拷贝+删会丢元数据**：`copyDelete` 已显式保留权限(`chmod`)、时间戳(`Chtimes`)、符号链接(`Symlink`)。属主(chown)需 root，非 root 时跳过。
- **跨分区目录**：暂不支持（需递归拷贝，列为后续）。

## 11. 跨平台对策（GOOS build tags）

| 平台 | 分区监测 | rm 劫持 | 状态 |
|---|---|---|---|
| Linux | `/proc/self/mountinfo`（设备号 major:minor） | `/usr/bin/rm` 或 `/bin/rm` + shell 包装 | ✅ 实现+测试 |
| macOS/BSD | `statfs`/`getfsstat`（枚举挂载点，待实现） | `/bin/rm`（BSD rm）+ shell 包装 | 🔲 编译通过，put 待实现 |
| Windows | 卷 API `GetVolumeInformation`（盘符，待实现） | 无 POSIX rm——机制不同（PowerShell/回收站 API） | 🔲 编译通过，功能不适用 |

**结构**：
- `mount_linux.go`（`//go:build linux`）：mountinfo 实现。
- `mount_other.go`（`//go:build !linux`）：暂返"平台未支持"，编译可通过。
- `install.go` 劫持逻辑是 POSIX 语义；Windows 无 `rm`，需单独机制。
- 编译：`CGO_ENABLED=0 GOOS=linux|darwin|windows go build`（三者均验证通过）。

**结论**：跨平台已具备**结构**（build tags + 平台接口），**功能先保证 Linux**（本机实测），macOS/BSD 用 statfs 补齐分区监测，Windows 属不同模型（另立机制）。

---

## 12. 数据库 + 策略引擎（工程化）

**数据库（自己维护垃圾桶，SQLite 纯 Go 静态）**：
- `~/.local/share/rmguard/trash.db`，表 `trash(id, orig, trash_path, deleted_at, size)`。
- `list` 按 `deleted_at` 排序（`ORDER BY`）；`restore/purge` 走 DB；`--age N` 按删除时间过滤。
- 垃圾文件仍在磁盘（分区桶/统一桶），清单在 DB。僵尸记录（绕过 rmguard 手动删桶文件）自动清理。
- 依赖 `modernc.org/sqlite`（无 CGO，单二进制静态）。

**策略引擎（包装薄壳 `exec rmguard rm`，策略在配置文件）**：
- `policy=move`（默认）：移到回收站（按 mode 分区桶/统一桶）。
- `policy=passthrough`：真删透传（exec 原 rm，保留参数/退出码）。
- `policy=centralized`：中心化跨区移动（统一桶 + 允许跨分区拷贝）。
- **不再用易误设的 `RMGUARD_REAL` env**——策略全在 Go 读配置。

**关键修复（工程化）**：
- 根/挂载点/Protected 列表**拒绝删除**（`rm -rf /`、`rm -rf /bin`、`rm -rf /mnt/shared` 防护）。
- restore **目标已存在拒绝覆盖**（防真删原文件）。
- `-` 开头文件名正确处理（已知 rm 选项跳过，其余视为路径）。
- coreutils 升级覆盖包装检测（`status` 提示重装）。
- busybox applet 透传（`/bin/busybox rm`）。
- 跨分区拷贝保留权限/时间戳/符号链接。

**单元测试**：`go test ./...`（findMount/sameDevice/isProtected/config/unescape/humanSize/dataDir 全过）。
**交叉编译**：linux/darwin/arm64/windows/amd64（带 SQLite）全通过。

---

*研究阶段文档。下一步：容器内原型验证，本机零改动。*
