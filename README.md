# rmguard

**防 `rm` 误删 · 同分区回收站**

纯 CLI（Go，单二进制）。拦截 `rm`，把删除重定向到**同分区回收站**（`rename` 原子、零拷贝、可还原），并保证原 `rm` **只改名备份、永不损坏、随时逐字节还原**。

## 核心原则

- **原 rm 只改名备份**（`mv <rm> <rm>.real`，原子可逆），**永不删除**。
- **真删走 `<rm>.real`**（原二进制），包装自己不实现删除。
- **同分区** `rename` = 瞬间、零拷贝；**跨分区默认拒绝**（`--cross` 可选，退化拷贝+删）。
- **分区监测**：解析 `/proc/self/mountinfo` 比较设备号（major:minor）。

## 命令

```
rmguard put <path...> [--cross] [--trash-dir <dir>]   移进同分区回收站
rmguard install                                       劫持 rm（改名备份 + 装包装）
rmguard uninstall                                     卸载并逐字节还原原 rm
rmguard list                                          列出回收站条目
rmguard restore <名字>                                还原
rmguard purge [--age N]                               真删
rmguard status                                        状态与占用
```

## 打包

```
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o rmguard .
```

## 测试（容器里，不碰本机系统）

```
docker run --rm -v $(pwd):/rmguard alpine:3.20 sh -c '...'
```

验证要点：装前后 `sha256sum /usr/bin/rm` 一致（金标准）；普通 `rm` 进回收站；`RMGUARD_REAL=1 rm` 真删走原 rm；卸载还原逐字节一致。
