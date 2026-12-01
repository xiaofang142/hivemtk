#!/usr/bin/env bash
#
# check_naked_goroutine.sh — 保留既有入口，统一调用仓库 CC-01 检查器。
#
# 用法：
#   在 user-server 根目录执行：
#     ./scripts/check_naked_goroutine.sh
#   或在任意位置（脚本会自动定位到 user-server 根目录）：
#     bash /path/to/user-server/scripts/check_naked_goroutine.sh
#
# 退出码：
#   0 = 通过；1 = 存在未保护且未登记的业务 spawn；2 = 检查器缺失。
# 闭包体 recover、登记标记及目录范围以根目录 scripts/check-naked-goroutine.py
# 为唯一口径；参数原样转发，支持 --self-test，不维护另一份 grep 规则。

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
CHECKER="${SCRIPT_DIR}/../../scripts/check-naked-goroutine.py"

if [[ ! -f "${CHECKER}" ]]; then
  echo "❌ 找不到 CC-01 检查器: ${CHECKER}" >&2
  exit 2
fi

exec python3 "${CHECKER}" "$@"
