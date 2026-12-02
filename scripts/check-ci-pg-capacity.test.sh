#!/usr/bin/env bash
set -u

ROOT=$(cd "$(dirname "$0")/.." && pwd)
CHECKER="$ROOT/scripts/check-ci-pg-capacity.py"
FAIL=0
N=0
WORK=$(mktemp -d /tmp/ci-pg-capacity-test.XXXXXX)
trap 'rm -rf "$WORK"' EXIT

ok()  { echo "  ✓ $*"; N=$((N + 1)); }
bad() { echo "  ✗ $*"; N=$((N + 1)); FAIL=$((FAIL + 1)); }

[ -f "$CHECKER" ] || { echo "FATAL: 找不到 $CHECKER"; exit 1; }

seed() {
  local d="$WORK/$1"
  mkdir -p "$d/.github/workflows" "$d/user-server/internal/config" "$d/user-server/internal/pkg/testutil"
  cat > "$d/user-server/internal/config/server.go" <<'GO'
package config

var DefaultPoolConfig = PoolConfig{
	MaxIdleConns:    50,
	MaxOpenConns:    200,
	ConnMaxIdleTime: 300,
}
GO
  cat > "$d/user-server/internal/pkg/testutil/testdb.go" <<'GO'
package testutil

const (
	testDBMaxOpenConns = 32
	testDBMaxIdleConns = 8
)
GO
  make_wf "$d" 400 400 both cmp
  echo "$d"
}

make_wf() {
  local d="$1" n1="$2" n2="$3" measure="$4" judge="$5"
  {
    echo 'name: Fake CI'
    echo 'on:'
    echo '  push:'
    echo '    branches: [main]'
    echo 'jobs:'
    echo '  alpha:'
    echo '    services:'
    echo '      postgres:'
    echo '        image: pgvector/pgvector:pg15'
    if [ "$n1" != "none" ]; then echo "        command: '-c max_connections=$n1'"; fi
    echo '        options: >-'
    echo '          --health-cmd "pg_isready -U admin"'
    echo '    steps:'
    echo '      - name: Checkout'
    echo '        uses: actions/checkout@v4'
    if [ "$measure" = both ] || [ "$measure" = one ]; then step_body "$judge" "$n1"; fi
    echo '  beta:'
    echo '    services:'
    echo '      postgres:'
    echo '        image: pgvector/pgvector:pg15'
    if [ "$n2" != "none" ]; then echo "        command: '-c max_connections=$n2'"; fi
    echo '        options: >-'
    echo '          --health-cmd "pg_isready -U admin"'
    echo '    steps:'
    echo '      - name: Checkout'
    echo '        uses: actions/checkout@v4'
    if [ "$measure" = both ]; then step_body "$judge" "$n2"; fi
  } > "$d/.github/workflows/user-server-ci.yml"
}

step_body() {
  local judge="$1"
  echo '      - name: 现测 PG 名额'
  echo '        run: |'
  echo '          set -euo pipefail'
  if [ "$judge" = cmp ]; then
    echo "          want=\$(grep -m1 -oE 'max_connections=[0-9]+' .github/workflows/user-server-ci.yml | cut -d= -f2)"
    echo "          got=\$(psql -U admin -d marketing_tools -Atc 'show max_connections')"
    echo '          if [ "$got" != "$want" ]; then echo "::error::容器没按声明起来（$got ≠ $want）"; exit 1; fi'
  else
    echo "          psql -U admin -d marketing_tools -Atc 'show max_connections'"
  fi
}

run() { (cd "$1" && python3 "$CHECKER" --repo . 2>&1); }

echo "F1 齐全 ⇒ 绿"
d=$(seed f1); out=$(run "$d"); rc=$?
[ "$rc" = 0 ] && ok "rc=0" || bad "rc=${rc}（须 0）：$(printf '%s' "$out" | tail -3)"

echo "F2 摘掉一处 command ⇒ 红且点名 job"
d=$(seed f2); make_wf "$d" none 400 both cmp >/dev/null
out=$(run "$d"); rc=$?
[ "$rc" = 1 ] && ok "rc=1" || bad "rc=${rc}（须 1）"
printf '%s' "$out" | grep -q 'alpha' && ok '点名 alpha' || bad '没点名 alpha'
printf '%s' "$out" | grep -q '没有显式名额' && ok '红因＝缺 command' || bad '红因不是缺 command'

echo "F3 两处声明值不等 ⇒ 红"
d=$(seed f3); make_wf "$d" 400 800 both cmp >/dev/null
out=$(run "$d"); rc=$?
[ "$rc" = 1 ] && ok "rc=1" || bad "rc=${rc}（须 1）"
printf '%s' "$out" | grep -q '不等' && ok '红因＝名额不等' || bad '红因不是名额不等'

echo "F4 一枚 job 没有现测步骤 ⇒ 红"
d=$(seed f4); make_wf "$d" 400 400 one cmp >/dev/null
out=$(run "$d"); rc=$?
[ "$rc" = 1 ] && ok "rc=1" || bad "rc=${rc}（须 1）"
printf '%s' "$out" | grep -q 'beta' && ok '点名 beta' || bad '没点名 beta'
printf '%s' "$out" | grep -q '没有现测' && ok '红因＝缺现测步骤' || bad '红因不是缺现测步骤'

echo "F5 现测步骤只 echo 不比对 ⇒ 红"
d=$(seed f5); make_wf "$d" 400 400 both echo >/dev/null
out=$(run "$d"); rc=$?
[ "$rc" = 1 ] && ok "rc=1" || bad "rc=${rc}（须 1）"
printf '%s' "$out" | grep -q '只印不判' && ok '红因＝只印不判' || bad '红因不是只印不判'

echo "F6 名额低于代码侧池上界之和 ⇒ 红且点名两个数"
d=$(seed f6); make_wf "$d" 200 200 both cmp >/dev/null
out=$(run "$d"); rc=$?
[ "$rc" = 1 ] && ok "rc=1" || bad "rc=${rc}（须 1）"
printf '%s' "$out" | grep -q '232' && ok '红因点名所需名额 232' || bad '没点名所需名额'
printf '%s' "$out" | grep -q '200' && ok '红因点名声明名额 200' || bad '没点名声明名额'

echo "F7 Go 源文件不在 ⇒ rc=2（不许当绿）"
d=$(seed f7); mv "$d/user-server/internal/config/server.go" "$d/user-server/internal/config/server.go.hidden"
out=$(run "$d"); rc=$?
[ "$rc" = 2 ] && ok "rc=2" || bad "rc=${rc}（须 2）：$(printf '%s' "$out" | tail -3)"
printf '%s' "$out" | grep -q 'internal/config/server.go' && ok '红因点名缺失的文件' || bad '没点名文件'

echo "F7b 文件在但上界字面量被改没 ⇒ rc=2 且点名形状"
d=$(seed f7b); sed -i.bak '/MaxOpenConns:/d' "$d/user-server/internal/config/server.go"; rm -f "$d/user-server/internal/config/server.go.bak"
out=$(run "$d"); rc=$?
[ "$rc" = 2 ] && ok "rc=2" || bad "rc=${rc}（须 2）：$(printf '%s' "$out" | tail -3)"
printf '%s' "$out" | grep -q 'MaxOpenConns' && ok '红因点名读不到的形状' || bad '没点名形状'

echo "F8 注释里多一处名额 ⇒ 红（现测步骤的 grep -m1 会读错）"
d=$(seed f8)
python3 - "$d/.github/workflows/user-server-ci.yml" <<'PY'
import sys
p = sys.argv[1]
lines = open(p, encoding="utf-8").read().splitlines(True)
lines.insert(3, "        # 举例：max_connections=999\n")
open(p, "w", encoding="utf-8").write("".join(lines))
PY
out=$(run "$d"); rc=$?
[ "$rc" = 1 ] && ok "rc=1" || bad "rc=${rc}（须 1）：$(printf '%s' "$out" | tail -3)"
printf '%s' "$out" | grep -q 'grep -m1' && ok '红因点名派生 grep' || bad '没点名派生 grep'

echo "REAL 真仓库 ⇒ 绿（本卡的 CI 字节必须同时满足这道门）"
out=$(run "$ROOT"); rc=$?
[ "$rc" = 0 ] && ok "rc=0" || bad "rc=${rc}（须 0）：$(printf '%s' "$out" | tail -6)"
printf '%s' "$out" | grep -qE 'postgres 服务 [0-9]+ 处' && ok '自证计数器在场' || bad '没有自证计数器'
printf '%s' "$out" | grep -qE '现测步骤 [0-9]+ 处' && ok '现测计数在场' || bad '没有现测计数'

echo
if [ "$N" -lt 10 ]; then
  echo "===== 用例：断言只跑到 ${N} 处（下界 10）＝有腿没执行，判红 ====="; exit 1
fi
if [ "$FAIL" = 0 ]; then echo "===== 用例：${N} 处断言全过（断言失败 0 处）====="; exit 0; fi
echo "===== 用例：$FAIL 处断言失败 ====="; exit 1
