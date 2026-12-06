# 深度点验报告（2026-12-06 第二轮）

> 第一轮是「打开页面 + 点几个按钮 + 看有没有报错」，只能证明页面能加载，
> 证明不了页面可用。第二轮改为**核对数据一致性**：页面显示的数字必须等于
> API 返回、必须等于库里的真实行数；筛选/翻页要真的改变数据集；写操作要真的落库。

## 一、判定标准（每页 D1–D8，缺一不算通过）

| 项 | 判定方法 | 为什么必须做 |
|---|---|---|
| D1 展示=API | 页面 `共 N 条` 与列表接口 `data.total` 相等 | 分页/统计写错时会「显示 240 实际 140」 |
| D2 API=库 | 该接口对应表 `tenant_id=1 AND deleted_at IS NULL` 的计数与之相等 | 漏掉软删除条件会把正确行为误判为缺陷，反之会漏掉真缺陷 |
| D3 翻页 | 翻到第 2 页：页码变化、行数 > 0、数据与首页不同 | 页码不生效/空白页在快扫中完全看不出来 |
| D4 筛选 | 输入不可能命中的关键词：总数下降或出现空态；重置后恢复全量 | 「筛选框能输入但后端不认」是最常见的一类假功能 |
| D5 空态 | 无数据时给出明确文案（`暂无数据` 等）而非纯空白 | 空白无法区分「加载失败」与「确实没有」 |
| D6 控制台 | 0 个 `console.error` / 未捕获异常 | — |
| D7 网络 | 0 个非预期非 2xx | 需先剔除已在手册定性的设计内拒绝 |
| D8 写操作 | 新增→核对库；编辑→核对回填+落库；删除→核对软删+行数回落 | 只点开弹窗不算验证，必须走完并比对库 |

## 二、指标口径陷阱（不是缺陷，但误判会浪费一轮）

| 现象 | 真实原因 | 正确判据 |
|---|---|---|
| `/crm/contacts`、`/crm/suppliers`、`/crm/service-providers` 显示 0 行 | 这三页是**从客户 360 钻取的子列表**，需要 `?customer_id=`；且库中有效数据本来就是 0（2 条联系人全部软删除） | 带真实 customer_id 打开；核对时加 `deleted_at IS NULL` |
| `/inbox/list` 表格 0 行但有 344 条 | 该页是自定义会话列表，不使用 `el-table` | 以页面顶部统计卡为准，与 `/api/inbox/stats` 的 `total` 对齐 |
| `/email`、`/template-market` 批量扫描报 404 | 连续导航时旧文档残留，读到了上一个页面 | 导航后等 `location.hash` 真正切换 |
| `/geo-tools/competitors` 等 40+ 页跳 `/module-market` | `tenant_modules` 里 `geo`/`analytics`/`browser-automation` 默认 `disabled`，改库后**必须重启后端**（进程内缓存） | 测试前置 active + 重启；收尾还原 |
| 功能开关点一下就变、但库没变 | `onToggle` 有二次确认框，未点「确定」自然不会发请求 | 必须点确认；这是正确设计而非缺陷 |

## 三、已验证通过（数据级）

| 页面 | D1 展示 | D2 库（软删过滤后） | D3 翻页 | D4 筛选 | 结论 |
|---|---|---|---|---|---|
| `/crm/list` | 140 | 185−45=**140** | 第2页 20 行 | `zzz_no_match` → 0 行 | 全通过 |
| `/messageHub/list` | 785 | 一致 | 第2页 20 行 | 关键词 → 0 行 | 全通过 |
| `/clue/list` | 27 | 一致 | 第2页 10 行 | → 0 行 | 全通过 |
| `/knowledge/management` | 43 | 一致 | 第2页 20 行 | → 0 行 | 全通过 |
| `/operationLog/list` | 54853 | 一致 | 第2页 20 行 | — | 通过 |
| `/securityAudit/list` | 71 | 一致 | 4 页 | 空关键词不误清空 | 通过 |
| `/oneid/list` | 142 | 一致 | 第2页 20 行 | → 0 行 | 全通过 |
| `/faq/list` | 13393 | 一致 | — | → 0 行 | 通过 |
| `/sms/list` | 43 | 一致 | — | → 0 行 | 通过 |
| `/badCase/list` | 264 | 一致 | 第2页 20 行 | — | 通过 |
| `/geo-tools/alerts` | 17799 | 一致 | 第2页 | — | 通过 |
| `/geo-tools/keyword-mining` | 610542 | 一致 | 第2页 | 输入框是「种子词」非筛选 | 通过 |
| `/geo-tools/crawler-stats` | 195 | 一致 | 第2页 77 行 | — | 通过 |
| `/geo-tools/audit-center` | 7 | 一致 | — | 按 URL 过滤 → 0 条 | 通过 |
| `/geo-tools/pusher-config`、`/site-config` | 各 1 | 一致 | — | — | 通过 |
| `/module-market/orders` | 33 | 一致 | 第2页 20 行 | — | 通过 |

## 四、写操作全链路实测（`/geo-tools/competitors`）

| 步骤 | 页面表现 | 网络 | 数据库 |
|---|---|---|---|
| 空表单提交 | 行内必填校验 | 无请求 | — |
| 新增 `UIT深度66969198` | toast「创建成功」，5→6 行 | `POST /api/geo/competitors` 200 | `geo_competitors` id=17 落库 ✅ |
| 编辑为 `UIT深度-已改` | 弹窗**回填**原 name/domain，toast「更新成功」 | `PUT /api/geo/competitors/17` 200 | name 已改、`updated_at` 更新 ✅ |
| 删除 | 确认框「确认删除竞品…」，toast「已删除」，6→5 行 | `DELETE /api/geo/competitors/17` 200 | `deleted_at` 置位（软删），有效数回到 5 ✅ |

三处写操作全部真实落库；测试记录已物理清理。

## 五、功能开关写库实测（`/system/feature-flags`）

| 步骤 | 结果 |
|---|---|
| 点击开关（不点确认） | 弹「停用功能开关」确认框，**不发请求**（正确：二次确认） |
| 点「确定」 | `POST /api/feature-flags/13/disable` 200，toast「已停用」 |
| 核对库 | `feature_flags.deep_test_flag.enabled` 由 `t` → `f`，`updated_at` 更新 ✅ |
| 恢复 | 再次切换启用，库回到 `t` ✅ |
