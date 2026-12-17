#!/bin/sh
# test-integration.sh — rmguard 容器集成测试（CI 用 alpine 跑真链路）
# 用法: docker run --rm -v "$PWD:/rmguard" alpine:3.20 sh /rmguard/test-integration.sh
set -u
R=/rmguard/rmguard
export HOME=/root
PASS=0
FAIL=0
ok() { PASS=$((PASS+1)); echo "  ✓ $1"; }
bad() { FAIL=$((FAIL+1)); echo "  ✗ $1"; }

cleanup() {
	rm -rf /root/.rmguard-trash /root/.local/share/rmguard /root/.config/rmguard \
		/root/uni-trash /root/.rmguard-test-* /root/-foo /root/f1 /root/f2 \
		/root/p1 /root/c1 /root/w1 /root/w2 /root/m1 /root/m2 2>/dev/null
}
trap cleanup EXIT

echo "== 1. DB: put/list/restore/purge =="
cleanup
# 门槛: 未同意条款时破坏性操作拒绝(返回非0)
$R purge --yes >/dev/null 2>&1
[ $? -ne 0 ] && ok "未同意拒绝 purge" || bad "未同意未拒绝"
$R agree >/dev/null 2>&1   # 同意条款(破坏性操作门槛)
echo a1 > /root/f1; echo a2 > /root/f2
$R put /root/f1 >/dev/null 2>&1; $R put /root/f2 >/dev/null 2>&1
[ -f /root/.local/share/rmguard/trash.db ] && ok "DB 创建" || bad "DB 未创建"
[ "$($R list 2>&1 | grep -c '删于')" = "2" ] && ok "list 2 条" || bad "list 条数错"
$R restore f1 >/dev/null 2>&1
[ -f /root/f1 ] && ok "restore" || bad "restore 失败"
$R purge --yes >/dev/null 2>&1
[ ! -f /root/f2 ] && ok "purge" || bad "purge 失败"

echo "== 2. 保护: 根/受保护路径拒绝 =="
$R put / >/dev/null 2>&1 && bad "put / 未拒绝" || ok "put / 拒绝"
$R put /bin >/dev/null 2>&1 && bad "put /bin 未拒绝" || ok "put /bin 拒绝"

echo "== 3. restore 覆盖拒绝 =="
echo c1 > /root/c1; $R put /root/c1 >/dev/null 2>&1
echo c1 > /root/c1
$R restore c1 >/dev/null 2>&1 && bad "restore 覆盖未拒绝" || ok "restore 覆盖拒绝"

echo "== 4. -foo 文件名 =="
echo x > /root/-foo
$R put /root/-foo >/dev/null 2>&1
[ -f /root/.rmguard-trash/-foo ] && ok "-foo 进桶" || bad "-foo 未进桶"

echo "== 5. 策略 passthrough 真删 =="
$R config policy=passthrough >/dev/null 2>&1
echo p1 > /root/p1; $R rm /root/p1 >/dev/null 2>&1
[ ! -f /root/p1 ] && ok "passthrough 真删" || bad "passthrough 未删"
$R config policy=move >/dev/null 2>&1

echo "== 6. 策略 centralized 中心化 =="
$R config mode=unified trash-dir=/root/uni-trash policy=centralized >/dev/null 2>&1
echo c1 > /root/c1; $R rm /root/c1 >/dev/null 2>&1
[ -f /root/uni-trash/c1 ] && ok "centralized 进统一桶" || bad "centralized 未进桶"
$R config mode=per-partition trash-dir= policy=move >/dev/null 2>&1

echo "== 7. 自动清理(默认手动/开启按容量) =="
cleanup
$R agree >/dev/null 2>&1   # cleanup 清标记, 重新同意
$R config auto-purge-size=0 >/dev/null 2>&1
echo g1 > /root/g1; $R put /root/g1 >/dev/null 2>&1
[ "$($R list 2>&1 | grep -c '删于')" = "1" ] && ok "默认手动不自动清" || bad "默认误清"
$R config auto-purge-size=1 >/dev/null 2>&1
$R list >/dev/null 2>&1   # 触发自动清理(1B 桶, 单文件>1B 全清)
[ "$($R list 2>&1 | grep -c '删于')" = "0" ] && ok "超容量自动清" || bad "自动清未生效"
$R config auto-purge-size=0 >/dev/null 2>&1

echo "== 8. install/uninstall 金标准 =="
HASH_BEFORE=$(sha256sum /bin/rm | cut -d' ' -f1)
$R install --yes >/dev/null 2>&1
echo w1 > /root/w1; rm /root/w1 >/dev/null 2>&1
[ -f /root/.rmguard-trash/w1 ] && ok "rm 经包装进回收站" || bad "rm 未进回收站"
$R config policy=passthrough >/dev/null 2>&1
echo w2 > /root/w2; rm /root/w2 >/dev/null 2>&1
[ ! -f /root/w2 ] && ok "rm passthrough 真删" || bad "rm passthrough 未删"
$R config policy=move >/dev/null 2>&1
$R uninstall --yes >/dev/null 2>&1
HASH_AFTER=$(sha256sum /bin/rm | cut -d' ' -f1)
[ "$HASH_BEFORE" = "$HASH_AFTER" ] && ok "金标准 sha256 一致" || bad "sha256 不一致"
[ ! -e /bin/rm.real ] && ok "无 rm.real 残留" || bad "rm.real 残留"
[ ! -e /usr/local/bin/rmguard ] && ok "rmguard 已移除" || bad "rmguard 残留"

echo ""
echo "=================================="
echo "结果: $PASS 通过, $FAIL 失败"
[ "$FAIL" = "0" ]
