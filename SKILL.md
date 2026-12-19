---
name: rmguard-deploy
description: 给 AI 部署辅助使用 rmguard（防 rm 误删·同分区回收站）——装/配/验证/边界/还原。遇到「部署 rmguard」「装 rmguard 防误删」「rmguard 拦截 rm」时使用。
---

# rmguard 部署辅助（给 AI）

> **用途**：AI 部署 rmguard——把 `rm` 变成**可逆删除**（移进回收站，不是真删）。本文档给 AI 快速部署/验证/还原。
> 仓库里的 `AGENT.md` 是详细教程（装/卸/配/用/边界/CI）；本文档是**部署辅助**（AI 上手就能装）。

## 它是什么（一句话）

`rmguard` 拦截 `rm` → 把文件**移进回收站**（同分区 `rename`，原子、瞬时）。原 `rm` 只**改名备份**（`/bin/rm.real`，逐字节保留，随时还原）。默认**不自动销毁**（只有显式 `purge` 才真删）。

## 部署步骤（AI 执行）

1. **拿二进制**：本仓库 release / 交叉编译（`go build`；跨平台：linux/darwin/windows × amd64/arm64）。
2. **安装**：`sudo ./rmguard install --target rm`
   - **Linux/BSD**：改名 `/bin/rm` → `/bin/rm.real`（SIP 不挡），装包装。
   - **macOS**：`/bin/rm` 是 SIP 保护——**用 PATH 包装**（`/usr/local/bin/rm` 薄壳 `exec rmguard rm` + 3 层 PATH：sshd `SetEnv` / `/etc/paths.d` / `launchctl setenv`），不碰 `/bin/rm`。
3. **验证**：`rmguard status`（已安装）+ 建测试文件 `rm x` → `rmguard list`（进桶）+ 原处没了。
4. **python 补全（可选）**：`sitecustomize.py` 到**系统 site-packages**（Linux `/usr/lib/python3.13/`、macOS `/Library/Python/3.9/`——python3 加载的位置，不是 dist-packages）——`os.remove/os.unlink/os.rmdir/shutil.rmtree/pathlib` → `rmguard rm`（回收站）。
5. **还原**：`rmguard uninstall`（逐字节还原 `rm.real`，可逆）。

## 配置要点

| 配置 | 默认 | 说明 |
|---|---|---|
| `mode` | `per-partition` | 同分区桶 / `unified` 统一桶 |
| `policy` | `move` | `move`（回收站）/ `passthrough`（真删透传）/ `centralized` / `refuse`（拒绝删除）|
| `cross` | `false` | 跨分区删除默认拒绝（`--cross` 或 `config cross=true`）|
| `protected` | `/bin,/usr,/etc,...` | 受保护路径拒绝删除（子路径允许进桶）|
| `auto-purge-age` | `0`（关）| 回收站条目超 N 天真删（0=手动）|

## 边界（AI 别踩坑）

- **`sudo rm` 绕过**——PATH 层物理拦不住（设计如此，不拦才对）。
- **`find -delete` / 绝对路径 `/bin/rm` / 语言 API**——不调 `rm`，绕过。
- **omp（pi-coding-agent）**——`rm` 是 Rust 内置（uutils coreutils 移植），不调系统 rm——拦不住。
- **回收站占空间**——`rmguard purge --age 30` 清理旧的（别让回收站灌满）。
- **AI 临时文件**——AI 自己的临时文件也会进桶占空间，AI 应显式 `purge` 或该机器配 `policy=passthrough`。

## 验证命令

```sh
rmguard status     # 安装状态 + 包装被覆盖检测
rmguard list       # 回收站条目（按时间排序）
rmguard stats      # 统计（总数/大小）
rmguard restore <名字>  # 还原（目标已存在拒绝覆盖）
rmguard purge --age 30 # 清 30 天前的
```
