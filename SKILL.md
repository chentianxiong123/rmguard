# SKILL.md — rmguard 使用/部署教程（给 AI 助手与运维）

> 一句话：**把 `rm` 变成可逆的删除**。原 `rm` 永不真删，只改名备份；恢复/真删由你显式控制。
> 本文档面向 AI 助手和部署者：讲清怎么装、怎么配、怎么用、有什么安全边界。

---

## 0. 它解决什么问题（为什么存在）

普通 `rm -rf` 一次误删就丢数据。rmguard 的承诺：

- **删除是可逆的**：`rm foo` 把文件**移进回收站**（同分区 `rename`，原子、瞬时），不是真删。
- **原 rm 永不删除**：安装时原 `/bin/rm` 只**改名备份**为 `/bin/rm.real`，逐字节保留。
- **默认不自动销毁**：只有你显式 `purge` 才真删（自动清理是可选开关，且只在你主动访问时顺带执行，无后台进程/无 cron）。
- **保护灾难路径**：根 `/`、挂载点本身、`protected` 列表（默认 `/bin,/usr,/etc,...`）拒绝删除；子路径允许进桶（可恢复）。

---

## 1. 安装（部署）

单二进制、纯 Go、静态链接（无 libc / 无动态依赖）。Linux 上直接替换 `rm`。

> **跨平台现状**：
> - **Linux**：完整支持（`/proc/self/mountinfo` 分区监测，真同分区 rename）。
> - **macOS/Windows**：代码结构已预留（`mount.go` 共享逻辑 + `rmpath_*.go` 平台路径），
>   当前分区监测降级为**单卷假设**——单卷可用，跨卷时 `rename` 返回 `EXDEV` 清晰报错（不静默丢数据）。
>   要实现真分区监测：只需实现 `readMounts`（macOS/BSD 用 `statfs`，Windows 用卷 API）。
> - **Windows 无 rm 可劫持**：`install` 会提示"此平台无 rm"；用 `rmguard put` 手动进桶。

### 1.1 快速安装（已构建）

```sh
# 0) 首次使用: 阅读并同意使用条款（破坏性操作门槛）
rmguard terms          # 查看条款
rmguard agree          # 同意（写标记, 一次即可）

# 1) 拷到目标机并放到 PATH
cp rmguard /usr/local/bin/rmguard
chmod 755 /usr/local/bin/rmguard

# 2) 劫持 rm（改名备份原 rm → /bin/rm.real，装薄壳包装）
rmguard install --yes   # 交互时输入 y 确认, 或 --yes 确定性通过

# 3) 验证
rmguard status        # 应显示已安装 + 包装未被覆盖
```

`rmguard install` 做了什么：
1. 把原 `rm`（如 `/bin/rm`）改名备份为 `rm.real`（**不删除**，原样保留）。
2. 把自己复制到 `/usr/local/bin/rmguard`。
3. 把 `rm` 写成一个**薄壳包装** `exec rmguard rm "$@"` —— 策略全部在 Go 里读配置文件，不依赖易误设的环境变量。

### 1.2 卸载（逐字节还原，可校验）

```sh
rmguard uninstall
# 校验: sha256sum /bin/rm 与装之前完全一致, 且无 rm.real 残留
```

> 若系统包管理器升级 `rm` 覆盖了包装，`rmguard status` 会检测到（包装标记丢失但 `rm.real` 仍在），提示你重新 install 或 uninstall。

### 1.3 从源码构建（交叉编译）

```sh
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o rmguard .
# 交叉编译到其他平台（纯 Go，无 cgo）
CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o rmguard .
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o rmguard.exe .
```

---

## 2. 配置（策略由配置文件决定，不是命令行参数）

路径：`~/.config/rmguard/config`（或 `$XDG_CONFIG_HOME/rmguard/config`）。

```sh
rmguard config                          # 查看当前配置
rmguard config mode=unified             # 设置
```

| 键 | 取值 | 说明 |
|---|---|---|
| `mode` | `per-partition`(默认) / `unified` | `per-partition`=回收站建在文件所在分区；`unified`=唯一回收站 `trash-dir` |
| `trash-dir` | 路径 | unified 的唯一回收站；空 = `~/.rmguard-trash` |
| `cross` | `true`/`false` | 是否允许跨分区（默认**拒绝**；`true` 时退化为拷贝+删） |
| `policy` | `move`(默认) / `passthrough` / `centralized` | 包装 `rm` 的策略：`move`=移桶；`passthrough`=真删透传；`centralized`=统一桶+允许跨分区 |
| `protected` | 逗号分隔路径 | 精确匹配的受保护路径（禁止删除整棵）；默认 `/bin,/usr,/etc,/lib,/lib64,/sbin,/boot,/proc,/sys,/dev,/run` |
| `auto-purge-age` | 天数 | 自动清理：条目超 N 天真删（0=关，默认手动） |
| `auto-purge-size` | 字节（可写 `10G`/`100M`） | 自动清理：回收站超容量从最旧清（0=关） |

### 2.1 三个策略怎么选

| 策略 | 行为 | 适合 |
|---|---|---|
| `move`（默认） | 移到回收站（按 `mode`） | 日常，最安全 |
| `passthrough` | **真删透传**（走原 rm，不回收） | 明确要真删的机器/用户（慎用！） |
| `centralized` | 中心化跨区移动（统一桶+允许跨分区拷贝） | 想所有删除集中到一个桶、跨分区也收 |

### 2.2 自动清理（默认手动）

rmguard 的哲学是**永不自动销毁**，所以自动清理是显式开关，且**只在访问时**（put/list/status）顺带清，无守护进程、无 cron：

```sh
rmguard config auto-purge-age=30    # 30 天前的条目自动真删
rmguard config auto-purge-size=10G  # 回收站超 10G 从最旧清
```

要完全手动：保持两个值都为 `0`，只用 `purge` 显式真删。

---

## 3. 使用

### 3.1 日常删除（走包装 `rm`）

```sh
rm foo                 # 进回收站（同分区 rename，原子）
rm -rf ./build/        # 目录也能收（子路径允许）
rm /mnt/shared/x       # 跨分区默认拒绝 → 报错；确需跨分区: rmguard put --cross /mnt/shared/x
```

> 包装只读配置决定策略；`passthrough` 时 `rm` 就是原样真删（等价原 rm）。`put` 是手动进桶（同策略引擎）。

### 3.2 查看 / 还原 / 真删

```sh
rmguard list                     # 按删除时间排序列出全部条目
rmguard restore foo              # 还原到原位（目标已存在则拒绝，防覆盖）
rmguard purge --yes              # 真删全部（默认; 需 agree + 确认/--yes）
rmguard purge --age 7 --yes      # 只真删 7 天前的
rmguard status                   # 状态 + 占用 + 包装被覆盖检测
rmguard stats                    # 统计（总数/大小/按删除日期）
```

> **确定性确认**：破坏性操作（`install`/`uninstall`/`purge`/`switch`/危险配置）需要
> ①先 `rmguard agree` 同意条款；②交互输入 `y`（默认 **No**）确认，或脚本用 `--yes` 确定性通过。
> 未同意条款时破坏性操作直接拒绝（返回 1），不会静默执行。

### 3.3 切换回收模式（自动迁移位置）

```sh
rmguard switch unified           # 切到统一桶（自动把现有条目迁移到新位置）
rmguard switch per-partition     # 切回分区桶
```

---

## 4. 安全边界（AI/运维必读）

1. **受保护路径不可删**：`/`、挂载点本身、`protected` 列表精确匹配。子路径（如 `/usr/local/bin/x`）允许进桶（可恢复）。
2. **跨分区默认拒绝**：只有 `cross=true`（或 `--cross`）才退化为拷贝+删。
3. **原 rm 永不删除**：卸载逐字节还原；`sha256sum /bin/rm` 可校验前后一致。
4. **restore 不覆盖**：目标已存在 → 拒绝（防还原时覆盖真数据）。
5. **破坏性操作需确认**：`install`/`uninstall`/`purge`/`switch`/危险配置（`policy=passthrough`、`cross=true`、`auto-purge-*`非0）需先 `agree` 同意条款 + 显式确认（交互 `y` 默认 No，或 `--yes`）。未同意直接拒绝。
6. **退出码**：put/restore/purge 失败返回 1（`rmguard` 包装可据此感知）；被门槛拒绝也返回 1。
7. **不依赖系统 rm 存在与否**：`passthrough` 走 `rm.real`；找不到原 rm 会明确报错（绝不静默真删）。

---

## 5. 给 AI 助手的集成要点

- **别用 `rmguard rm` 处理 AI 自己的临时文件**：AI 工作目录里的文件会进回收站占空间。AI 应显式 `rmguard purge --age 0` 清理，或该机器配 `policy=passthrough`（若确实要真删）。
- **在脚本里用 `rmguard` 代替 `rm`**：同参数。`rm -rf dir` 的目录会被收进桶（子路径允许）。
- **判断是否已装**：`rmguard status` 输出含"已安装/未安装"。包装被覆盖（如 `coreutils` 升级）会检测并提示。
- **批量操作记得 purge**：长时间运行后回收站会变大；`rmguard purge --age 30` 清旧的。
- **CI 里别自动装/卸 rm 包装**：容器内 `rm` 可能是 busybox 软链，`install` 会改名备份；在一次性容器里用 `put`/`list` 即可，别 `install` 全局 `rm`。

---

## 6. 故障排查

| 现象 | 原因 | 处理 |
|---|---|---|
| `rm foo` 报"跨分区删除被拒绝" | 文件在别的分区、`cross=false` | `rmguard put --cross foo` 或 `config cross=true` |
| `rmguard restore x` 报"目标已存在" | 原位已有同名 | 先处理原位文件，再 restore |
| `rmguard status` 报包装被覆盖 | coreutils 升级覆盖了包装 | `rmguard uninstall && rmguard install` |
| `purge` 报"真删失败 permission denied" | 桶内文件权限/属主 | 以属主身份 purge，或手动处理 |
| 回收站越来越大 | 忘了 purge / 没开自动清理 | `purge --age 30` 或 `config auto-purge-age=30` |

---

## 7. 开发者：跑测试

```sh
go test ./...                                # 单测（99%+ 覆盖率）
go test -coverprofile=coverage.out ./...     # 带覆盖率
docker run --rm -v $PWD:/rmguard alpine:3.20 sh /rmguard/test-integration.sh  # 容器集成
```

CI（`.github/workflows/ci.yml`）**仅手动触发**（`workflow_dispatch`，**不自动推送/不自动跑**）：**多平台多架构交叉编译**（linux/darwin/windows × amd64/arm64，6 版本 + artifact 上传）+ gofmt + 覆盖率 + 容器集成测试。

### 给 AI 管理（rmguard 项目）

- **CI 触发**：`workflow_dispatch`（GitHub Actions 手动 Run）——**不会自动推送触发**；AI 要跑 CI 就手动触发。
- **多版本**：build job 的 matrix 交叉编译 6 个平台/架构（linux/darwin/windows × amd64/arm64），产物上传 artifact。
- **提交规范**：改动后 `git add + commit`（不要动 CI 触发器）；推送走 `git push origin master`。
- **维护**：`go test ./...` 验证；**跨架构**（darwin/linux/windows）改动注意 `exec_real_*.go`、`install_target_*.go` 的 build tag。
- **skill 使用**：本 SKILL.md 就是给 AI 的——装/卸/配/用/边界/CI 全在；AI 遇到 rmguard 相关任务直接读本文档。
