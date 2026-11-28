# 06_BRANCH_CONTRACT — 主线/支线验收契约（R2）

- 范围：管理员配置旅程 + 用户消息旅程 + 触达/GEO/系统/统计支线
- 环境：本地 `hivemtk`（commit `46aa8411b` + 本轮未提交补丁），PG 8202、Redis 8203、user-server 8204、Vite 8211
- 证据方式：ego-browser 真人操作、curl、psql 只读、服务日志
- 预算：本轮不限步数，按分支推进；每个 FAIL 必须有最小复现

## A. PERSONA

| ID | 角色 | 目标 | 关注点 |
|---|---|---|---|
| P-A | 新接手的运营管理员 | 配好渠道账号、线索/客服智能体、识别码，能收到消息 | 配置是否闭环、字段是否可理解、保存后是否立刻生效 |
| P-B | 一线客服 | 从统一收件箱看客户消息、AI 回复、人工回复 | 消息是否实时、AI 回复是否可见、人工回复是否送达 |
| P-C | 受限坐席（customer_service） | 只看到授权菜单，不越权 | 菜单/接口权限一致、撤销授权立即生效 |
| P-D | 老板/分析师 | 看线索、客户 360、触达/GEO/统计 | 数据是否真实、归因是否完整、页面是否报错 |

## B. 旅程与 AC

### J-R1 管理员配置（P-A）
| AC-ID | 类型 | 预期 | 判定 |
|---|---|---|---|
| AC-R01 | UI | 能在「线索发现智能体」页创建并看到新智能体 | 页面行出现、API 返回 `agent_type=lead_mining` |
| AC-R02 | UI | 能在「渠道账号」页创建 TikTok 账号，绑定自动回复+线索智能体 | 列表行显示账号/渠道/绑定 |
| AC-R03 | UI | 生成并展示账号识别码，复制入口可用 | 列表/识别码页出现 `cid_...` |
| AC-R04 | UI+MACHINE | 撤销 customer_service 的 `badCase` 后，cs01 菜单立即消失；授超管专属节点被拒 | 菜单节点数/接口 400 |
| AC-R05 | UI+MACHINE | 能创建线索通知路由并在列表显示接收员工/通道 | POST 200、列表含 route_id |
| AC-R06 | UI+MACHINE | GEO 品牌配置可保存并以正常中文回显 | PUT 200、GET 中文正常 |
| AC-R07 | UI | 触达 Pipeline 列表/统计可加载，无 Steps 解析错误 | 页面统计、服务日志无 `解析 Steps 失败` |

### J-R2 用户消息主线（P-B/P-D）
| AC-ID | 类型 | 预期 | 判定 |
|---|---|---|---|
| AC-R10 | MACHINE | 合法 identify_code 上报 → 200 accepted，message_hub 落 inbound | HTTP 200、acks accepted、DB 行 |
| AC-R11 | MACHINE | 同 event_id 重放 → duplicate，不新增行 | acks duplicate、hub 行数不变 |
| AC-R12 | MACHINE | 错误 identify_code → 401，不落库 | HTTP 401 |
| AC-R13 | MACHINE+UI | 上报后统一收件箱出现会话，预览/未读/最后消息正确 | `inbox_conversations` 行 + UI 行 |
| AC-R14 | MACHINE+UI | 客户识别入库；客户 360 可按姓名搜到，来源账号/会话/触达时间非空 | `customers` 行 + `basic_info` |
| AC-R15 | UI+MACHINE | AI 回复在收件箱线程中可见，且不与客户消息重复 | `/messages` 含 ai + customer，无重复 |
| AC-R16 | UI+MACHINE | 人工从收件箱回复：找到客服会话、写入 session_messages、外发入队 | POST 200 且 hub outbound 行 |
| AC-R17 | MACHINE | 线索智能体对高意向消息产出判定的线索入库 | `clues`/`lead_mining_judgements` 新行 |

### J-R3 支线（P-C/P-D）
| AC-ID | 类型 | 预期 | 判定 |
|---|---|---|---|
| AC-R20 | UI | cs01 只看到授权菜单，撤销后立即消失 | ego-browser 侧栏 |
| AC-R21 | UI | 线索通知路由在管理员 UI 可见 | 页面行 |
| AC-R22 | UI | GEO 配置页中文正常、保存后可回显 | 输入框/正文 |
| AC-R23 | UI | 数据大屏/漏斗/LLM 用量/监控/消息中台可打开且有数据 | 页面文本 |
| AC-R24 | UI | 触达 Pipeline 统计与 20 条任务一致 | 页面/接口 |

## C. 数据来源

- 本地真实入库（PG `user_db`）+ 真实 HTTP 上报（`/api/channelbus/ingest`）
- LLM 依赖：本地 llama.cpp 未部署；公网 `api.llm7.io` 不可达 ⇒ 生成类 AC 只能验证降级/可见性，不能验证真实语义质量
- 线上：只读匿名面（health/version），认证后 UNREACHABLE

## D. 预算与换路

- 主线上报使用独立 conversation_id；连续 2 步无进展切换入口/API
- 写操作仅限测试数据（本地 demo），不触碰线上
