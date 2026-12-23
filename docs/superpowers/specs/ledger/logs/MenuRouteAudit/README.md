# 菜单与路由授权审计

在产品仓库根目录执行 `python3 scripts/menu-route-role-audit.py`。默认使用 Go 测试库导出路由守卫档位，也可以用 `--guards` 指定同一版本的档位 TSV。每次执行在本目录下按时间新建结果目录。

`block-dead.tsv` 记录打开页面即被拒绝的路由，`block-residual.tsv` 记录受限的页内动作，对照 `scripts/menu-block-residual.baseline` 复核。`unrouted-api.tsv` 用于定位缺失的后端路由。2026-12-07 的本地审计目录 `20261207-211438` 包含这三份表和另外七份分类表。各次运行的明细只在本地保存。

该目录按 `scripts/check-battery-identity.py` 的 `NOT_A_BATTERY` 登记，存放静态审计结果，不计入压测批次。
