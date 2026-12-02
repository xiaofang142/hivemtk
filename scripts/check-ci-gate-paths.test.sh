#!/usr/bin/env bash
set -u

ROOT=$(cd "$(dirname "$0")/.." && pwd)
CHECKER="$ROOT/scripts/check-ci-gate-paths.py"
FAIL=0
WORK=$(mktemp -d /tmp/ci-gate-paths-test.XXXXXX)
trap 'rm -rf "$WORK"' EXIT

ok()  { echo "  ✓ $1"; }
bad() { echo "  ✗ $1"; FAIL=$((FAIL + 1)); }

[ -f "$CHECKER" ] || { echo "FATAL: 找不到 $CHECKER"; exit 1; }

seed() {
  local d="$1"
  mkdir -p "$d/.github/workflows" "$d/scripts"
  cat > "$d/scripts/check-fake.py" <<'PY'
#!/usr/bin/env python3
BASELINE = "scripts/check-fake.baseline"
PY
  : > "$d/scripts/check-fake.baseline"
}

wf() {
  local d="$1" paths="$2"
  {
    echo 'name: Fake CI'
    echo 'on:'
    echo '  push:'
    echo '    branches: [main]'
    if [ "$paths" = "__NONE__" ]; then
      echo '  pull_request:'
      echo '    branches: [main]'
    else
      echo "$paths"
      echo '  pull_request:'
      echo '    branches: [main]'
      echo "$paths"
    fi
    echo 'jobs:'
    echo '  gates:'
    echo '    runs-on: ubuntu-latest'
    echo '    steps:'
    echo '      - name: fake gate'
    echo '        run: python3 scripts/check-fake.py'
  } > "$d/.github/workflows/fake.yml"
}

wf_make() {
  local d="$1" paths="$2" target="$3"
  {
    echo 'name: Fake CI make'
    echo 'on:'
    echo '  push:'
    echo '    branches: [main]'
    echo "$paths"
    echo '  pull_request:'
    echo '    branches: [main]'
    echo "$paths"
    echo 'jobs:'
    echo '  gates:'
    echo '    runs-on: ubuntu-latest'
    echo '    steps:'
    echo '      - name: fake gate'
    echo '        run: python3 scripts/check-fake.py'
    echo '      - name: make gate'
    echo '        run: |'
    echo "          make $target"
    echo '          # make zz-comment-only'
  } > "$d/.github/workflows/fakemake.yml"
}

echo "G1 缺 paths ⇒ 红"
d="$WORK/g1"; seed "$d"
wf "$d" "    paths:
      - 'user-server/**'"
out=$(cd "$d" && python3 "$CHECKER" --repo . 2>&1); rc=$?
if [ "$rc" -eq 1 ]; then ok "rc=1"; else bad "rc=${rc}（期望 1）"; fi
echo "$out" | grep -q 'scripts/check-fake.py' \
  && ok '红因点名门脚本' || bad '红因没点名门脚本'
echo "$out" | grep -q 'scripts/check-fake.baseline' \
  && ok '红因点名基线（从门源码派生，不是手抄）' || bad '红因没点名基线'
echo "$out" | grep -q 'fake.yml' && ok '红因点名工作流' || bad '红因没点名工作流'

echo "G2 补齐 ⇒ 绿"
d="$WORK/g2"; seed "$d"
wf "$d" "    paths:
      - 'user-server/**'
      - 'scripts/check-fake.py'
      - 'scripts/check-fake.baseline'"
out=$(cd "$d" && python3 "$CHECKER" --repo . 2>&1); rc=$?
if [ "$rc" -eq 0 ]; then ok 'rc=0'; else bad "rc=${rc}（期望 0）"; echo "$out" | sed 's/^/      /'; fi
echo "$out" | grep -qE '无 paths 过滤' && bad 'G2 里明明有 paths，却报了"无过滤"' || ok '未误报"无过滤"'

echo "G2b 完全没有 paths（每次触发）⇒ 放行，但必须明说"
d="$WORK/g2b"; seed "$d"
wf "$d" "__NONE__"
out=$(cd "$d" && python3 "$CHECKER" --repo . 2>&1); rc=$?
if [ "$rc" -eq 0 ]; then ok 'rc=0'; else bad "rc=${rc}（期望 0）"; echo "$out" | sed 's/^/      /'; fi
echo "$out" | grep -qE '无 paths 过滤' && ok '打印了"无 paths 过滤⇒每次触发"' \
  || bad '放行却没说明理由（静默通过＝恒绿的另一种形态）'

echo "G3 真仓库 ⇒ 绿 + 计数器对得上"
out=$(cd "$ROOT" && python3 "$CHECKER" --repo . 2>&1); rc=$?
if [ "$rc" -eq 0 ]; then ok 'rc=0'; else bad "rc=${rc}（期望 0）"; echo "$out" | sed 's/^/      /'; fi
scanned=$(printf '%s\n' "$out" | grep -oE '工作流 [0-9]+ 份' | head -1 | grep -oE '[0-9]+')
real=$(ls "$ROOT/.github/workflows" | grep -cE '\.ya?ml$')
if [ -n "$scanned" ] && [ "$scanned" = "$real" ]; then ok "自证 scanned=$scanned = 独立复算 $real"; else bad "自证 '$scanned' ≠ 独立复算 $real"; fi
printf '%s\n' "$out" | grep -qE '派生判据文件 [1-9][0-9]* 份' \
  && ok '派生集非空' || bad '派生集为空/异常（判据文件没被抓到）'
mkself=$(printf '%s\n' "$out" | grep -oE 'make 站点 [0-9]+ 处' | head -1 | grep -oE '[0-9]+')
mkreal=$(grep -hE "run:[[:space:]]+make[[:space:]]+[a-z]" "$ROOT"/.github/workflows/*.yml | wc -l | tr -d ' ')
if [ -n "$mkself" ] && [ "$mkself" = "$mkreal" ] && [ "$mkreal" -ge 1 ]; then
  ok "make 站点自证 ${mkself} = 独立复算 ${mkreal}（非空）"
else
  bad "make 站点自证 '$mkself' ≠ 独立复算 '$mkreal'（为 0 即判据没牙）"
fi
if [ "$(grep -c "^      - 'Makefile'$" "$ROOT/.github/workflows/user-server-ci.yml")" = "2" ]; then
  ok 'user-server-ci.yml 两条 paths 均含 Makefile'
else
  bad "Makefile 没同时进 push 与 pull_request 的 paths（计数=$(grep -c "^      - 'Makefile'$" "$ROOT/.github/workflows/user-server-ci.yml")，期望 2）"
fi

echo "G4 工作流目录不存在 ⇒ rc=2"
d="$WORK/g4"; mkdir -p "$d/scripts"
out=$(cd "$d" && python3 "$CHECKER" --repo . 2>&1); rc=$?
if [ "$rc" -eq 2 ]; then ok 'rc=2（没跑过 ≠ 绿）'; else bad "rc=${rc}（期望 2）"; fi

echo "G5 run: make <target> 站点 ⇒ paths 缺 Makefile 必红／补齐必绿／目标不存在必红"
d="$WORK/g5"; seed "$d"
printf 'zz-fake-target:\n\t@echo ok\n' > "$d/Makefile"
p_nmk="    paths:
      - 'scripts/check-fake.py'
      - 'scripts/check-fake.baseline'"
p_ok="    paths:
      - 'scripts/check-fake.py'
      - 'scripts/check-fake.baseline'
      - 'Makefile'"
wf_make "$d" "$p_nmk" zz-fake-target
out=$(cd "$d" && python3 "$CHECKER" --repo . 2>&1); rc=$?
if [ "$rc" -eq 1 ]; then ok 'paths 缺 Makefile ⇒ rc=1'; else bad "rc=${rc}（期望 1）"; printf '%s\n' "$out" | sed 's/^/      /'; fi
printf '%s\n' "$out" | grep -q '`Makefile`' \
  && ok '红因点名 Makefile' || bad '红因没点名 Makefile'
printf '%s\n' "$out" | grep -q 'fakemake.yml' \
  && ok '红因点名带 make 站点的工作流' || bad '红因没点名 fakemake.yml'
wf_make "$d" "$p_ok" zz-fake-target
out=$(cd "$d" && python3 "$CHECKER" --repo . 2>&1); rc=$?
if [ "$rc" -eq 0 ]; then ok 'paths 补上 Makefile ⇒ rc=0'; else bad "rc=${rc}（期望 0）"; printf '%s\n' "$out" | sed 's/^/      /'; fi
wf_make "$d" "$p_ok" zz-not-in-makefile
out=$(cd "$d" && python3 "$CHECKER" --repo . 2>&1); rc=$?
if [ "$rc" -eq 1 ]; then ok 'CI 调 Makefile 里没有的目标 ⇒ rc=1'; else bad "rc=${rc}（期望 1）"; printf '%s\n' "$out" | sed 's/^/      /'; fi
printf '%s\n' "$out" | grep -q 'make zz-not-in-makefile' \
  && ok '红因点名那条不存在的目标' || bad '红因没点名缺失目标'

echo "G6 run 块里注释形式的 make 不计入站点"
d="$WORK/g6"; seed "$d"
printf 'zz-fake-target:\n\t@echo ok\n' > "$d/Makefile"
wf_make "$d" "$p_ok" zz-fake-target
out=$(cd "$d" && python3 "$CHECKER" --repo . 2>&1); rc=$?
if [ "$rc" -eq 0 ]; then ok 'rc=0'; else bad "rc=${rc}（期望 0）"; printf '%s\n' "$out" | sed 's/^/      /'; fi
printf '%s\n' "$out" | grep -q 'make 站点 1 处' \
  && ok '只计入执行位那一枚（make 站点 1 处）' || bad "站点计数不是 1：$(printf '%s\n' "$out" | grep -oE 'make 站点 [0-9]+ 处')"
printf '%s\n' "$out" | grep -q 'zz-comment-only' \
  && bad '注释里提到的目标被当成站点（本该剥掉）' || ok '注释行未产生站点'

echo
if [ "$FAIL" -eq 0 ]; then echo "全部通过"; exit 0; else echo "失败 $FAIL 格"; exit 1; fi
