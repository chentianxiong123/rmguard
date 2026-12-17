# rmguard

**防 `rm` 误删 · 同分区回收站 · 永不自动销毁数据**

纯 CLI（Go，单二进制，静态）。拦截 `rm`，把删除重定向到**回收站**（`rename` 原子、零拷贝、可还原），并保证原 `rm` **只改名备份、永不损坏、随时逐字节还原**。

> 📖 **AI 助手/部署者请读 [SKILL.md](SKILL.md)**：安装/配置/策略/安全边界/集成要点，一页讲清。
>
> 🌐 **平台**：Linux 完整支持（分区监测）；macOS/Windows 单卷可用、跨卷清晰报错（分区监测待实现，代码结构已预留）。
>
> 🛡️ **确定性确认**：破坏性操作（install/uninstall/purge/switch/危险配置）需先 `rmguard agree` 同意条款 + 显式确认（交互 `y` 默认 No，或 `--yes`）；未同意直接拒绝。

---

## 背景故事（为什么写这个）

玩 AI 一年了。这一年里，**被 AI 毁掉数据已经不止 10 次**——有几次是 AI 直接 `rm -rf` 把我的目录连根拔了，有几次是它改错了文件，还有几次是它把我的备份链搞乱，等我发现时已经回不去了。

一开始我怪 AI，后来发现**真正的问题是我自己**：我把 `rm` 这种**瞬间、不可逆**的删除手段，直接交给了"会出错的东西"。AI 再聪明，它也只是一个会执行命令的程序；而 `rm -rf` 这种命令**没有任何后悔药**。

所以这次我受够了，开始**规范化**：把"删除"这件事本身变成**可逆**的。不管将来是 AI 手滑、还是我手滑，删掉的东西都还能回来。这就是 `rmguard`。

**设计哲学（一句话）：rmguard 永不自动销毁数据。**

---

## 核心原则

- **原 rm 只改名备份**（`mv <rm> <rm>.real`，原子可逆），**永不删除**。
- **真删走 `<rm>.real>`**（原二进制），包装自己不实现删除。
- **同分区** `rename` = 瞬间、零拷贝；**跨分区默认拒绝**（`--cross`/`centralized` 可选，退化拷贝+删）。
- **分区监测**：解析 `/proc/self/mountinfo` 比较设备号（major:minor）。
- **模式/策略靠配置文件**（不是靠参数）——防止哪天忘了、误用。

## 回收策略（`rmguard config policy=...`）

| policy | 行为 |
|---|---|
| `move`（默认） | 移到回收站（按 `mode`：分区桶 / 统一桶） |
| `passthrough` | **真删透传**（走原 rm，不回收；用于明确想真删） |
| `centralized` | **中心化跨区移动**（统一桶 + 允许跨分区拷贝） |

`mode=per-partition`（默认，每个挂载点一个桶）｜`mode=unified`（统一桶 `trash-dir`，空则 `~/.rmguard-trash`）。

## 保护（拒绝删除）

以下路径**直接拒绝删除**（保护，不回收）：`/`、各**挂载点本身**、以及 `protected` 列表（默认 `/bin,/usr,/etc,/lib,/lib64,/sbin,/boot,/proc,/sys,/dev,/run`）。

子路径（如 `/usr/local/bin/x`）允许进回收站（可恢复）。这样 `rm -rf /`、`rm -rf /bin`、`rm -rf /mnt/shared` 这类**灾难命令被直接拦下**。

## 垃圾清理政策（`rmguard config auto-purge-*`）

**默认手动**：只有 `purge` 显式真删，任何东西不自动消失——安全第一。

**可选自动**（显式开启才生效）：
```
rmguard config auto-purge-age=30     # 超过30天的条目自动真删(0=关)
rmguard config auto-purge-size=10G   # 回收站超10G时从最旧开始清(0=关)
```
在**访问时**（`put`/`list`/`status`）顺带清理，**无后台守护进程**、无 cron，不会半夜偷偷删东西。

## 命令

```
rmguard put <path...> [--cross] [--mode ...] [--trash-dir <dir>]   移进回收站
rmguard install                                                     劫持 rm（改名备份 + 装包装）
rmguard uninstall                                                   卸载并逐字节还原原 rm
rmguard list                                                        按删除时间列出（DB）
rmguard restore <名字>                                              还原（目标已存在拒绝覆盖）
rmguard purge [--age N]                                             真删
rmguard status                                                      状态与占用
rmguard stats                                                       统计（总数/大小/按天）
rmguard switch per-partition|unified                                切换模式并迁移条目
rmguard config [mode=...] [policy=...] [protected=...] [auto-purge-*]  查看/设置配置
```

## 数据库

回收清单在 **SQLite**（纯 Go，静态）`~/.local/share/rmguard/trash.db`；垃圾文件在磁盘桶。`list` 按**删除时间排序**；僵尸记录（绕过 rmguard 手动删桶文件）自动清理。

## 已处理的坑

- 🔴 `rm -rf /`、挂载点、受保护目录 → **拒绝删除**
- 🔴 原 rm 被 `RMGUARD_REAL` env 误设 → **移除该机制，策略全在配置文件**
- 🟠 coreutils 升级覆盖包装 → `status` 检测并提示重装
- 🟠 restore 覆盖真删原文件 → **目标已存在拒绝**
- 🟠 `-foo` 文件名 → `isRmFlag` 正确区分（`-rf` 是选项、`-foo` 是路径）
- 🟠 busybox applet 透传（`/bin/busybox rm`）
- 🟡 回收站堆积 → `purge --age` / 自动清理政策
- 🟡 索引不一致 → DB 自维护 + 僵尸清理

## 开发

```
# 打包（静态）
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o rmguard .

# 单元测试（覆盖率）
go test -coverprofile=coverage.out ./... && go tool cover -func=coverage.out | tail -1

# 容器集成测试（不碰本机系统；金标准: 装前后 /bin/rm sha256 一致）
docker run --rm -v "$PWD:/rmguard" alpine:3.20 sh /rmguard/test-integration.sh
```

## CI

[GitHub Actions](./.github/workflows/ci.yml) **手动触发**（`workflow_dispatch`，不自动）——build、交叉编译、gofmt、覆盖率、容器集成测试。
