# 渠道硬编码统计：范围、场景与复核方法

与[技术方案](2026-12-23-account-routing-design.md)、[逐码矩阵](2026-12-23-account-routing-catalog.md)、[账号身份与调用链](2026-12-23-account-routing-identity.md)配套。以下数量回答三个不同问题：源码中哪里出现过这个词，哪里用它改变了行为，改造时还要沿调用链检查什么。

## 1. 从哪张表开始

- **查某个动作**：打开[路由与依赖清单](2026-12-23-account-routing-routes.tsv)，按场景号筛选，再看用途和建议去向。`P12.05` 在 `S/service/outbound_lifecycle.go:174` 规定抖音、小红书、QQ 的私聊批次范围，`H12.04` 在同文件 237–240 行调用它，影响 AI 投递路径。搜平台名称只能找到前者。
- **查某个码**：在[逐行候选](2026-12-23-account-routing-hardcodes.tsv)把「命中词」按英文逗号拆分，精确匹配后用「关联编号」回查上表。`wecom`、`wecomcs` 和 `wecom_listener` 要分开。一个候选可落入多个区间，同一组也可包含多行。
- **查漏和查测试**：在[扫描索引](2026-12-23-account-routing-scan.tsv)查路径。行号从 1 起，`3,5-7` 表示 3、5、6、7 行，`-` 表示该列无命中。TSV 使用 UTF-8 和制表符，场景号、行号列按文本导入，以保留前导零和区间。

## 2. 范围与基线

产品仓 `hivemtk-user@5ec6ea7321eb05ef8a2ea8d19bc9945e7664882d` 取 `user-server/`、`user-web/`、`migrations/`、`embed-sdk/`、`packages/` 下 Git 跟踪文件；扩展 `hivemtk-bridge@0ce03b31c66816fe6729ee245d184dd90b9d265c` 独立取 Git 跟踪文件，表内统一加 `user-web/bridge/` 前缀。不要沿产品仓软链接再扫一次。`sagex@fed80211c6e27bd58634fbfa7daaf9f0bd3eb2f8` 只核对接入边界，未把其内部调用计入三端。

两个仓分别列出 7,872 和 231 个路径。保留普通非软链接文件，后缀限 `.go .js .mjs .ts .jsx .tsx .vue .html .sql .json .yml .yaml .sh .py .css .scss .cjs .toml`，排除路径含 `lock.json` 的文件。共 8,017 个，3,361 个至少命中一行。优先归类测试、迁移、国际化、SDK/包、命令，再按目录归类。`S/` 和 `W/` 用在正文源码引用时分别缩写 `user-server/internal/` 和 `user-web/src/`。

| 范围 | 文件 | 有命中文件 | L 字面行 | K 符号行 | N 名称行 | D 动态行 |
|---|---:|---:|---:|---:|---:|---:|
| S 服务端 internal | 2863 | 927 | 1352 | 489 | 8346 | 2917 |
| W Web 的 src、browser_automation/src、public | 674 | 351 | 294 | 0 | 4353 | 475 |
| B 扩展的 src、packages、manifest.json | 76 | 58 | 121 | 0 | 466 | 158 |
| T 测试、样例夹具、模拟对象 | 3790 | 1797 | 5606 | 1312 | 13369 | 2335 |
| M 迁移 | 338 | 115 | 242 | 21 | 343 | 263 |
| I 国际化 | 122 | 49 | 205 | 0 | 1388 | 16 |
| X 其余目录，含脚本和生成文件 | 94 | 41 | 173 | 3 | 1756 | 17 |
| C 服务端 cmd | 42 | 17 | 32 | 23 | 184 | 24 |
| E 产品 embed-sdk、packages | 18 | 6 | 7 | 0 | 20 | 6 |
| 合计 | 8017 | 3361 | 8032 | 1848 | 30225 | 6211 |

### 怎样找候选

先取逐码矩阵的 34 码，再加入下列 82 个检索词，去重共 116 个。包含旧码、别名、接入标记、常见缩写及同形词。检索词不会自动成为支持码。

```text
bili bilibili_web b站 dingding douyin_dm douyin_shop_web douyin_web dt feige group_dm
in_app individual_wechat jd_chat jd_web jingdong jinritemai ks kuaishou_shop_web kuaishou_web kuaishouxiao
kwaixiaodian lark mail official_account pdd_web personal_wechat pinduoduo qianniu qq_bot qqbot
qywx sagex shopee_seller shopee_web taobao_web tg tiktok_web tmall wa walmart walmart_web wb
web_widget webchat webembed webhook wechat_bot wechat_group wechat_kf wechat_mp wechat_official
wechat_official_account wechat_personal wechat_work wechatwork wecom_app wecom_app_bot wecom_bot wecom_cs
wecom_customer_service wecom_external wecom_kf wecom_robot wecom_sagex weibo_web weixin_kf weixin_official
wework widget work_weixin wx wx_official wx_personal wx_public wxkf wxmp wxwork wxwork_listener
xhs xhs_web xianyu_web xiaohongshu_web
```

按物理行去首尾空白，跳过空行及以 `//`、`/*`、`* `、`<!--`、`-- `、`# ` 开头的行，去掉空白后跟 `//` 的行尾部分。按 **L → K → N → D** 优先级每行只记一次，合计 46,316 行。

1. **L**：单引号、双引号或反引号之间整个词匹配，忽略大小写。`user-web/` 下非 `<` 开头的行还匹配行首、逗号或左花括号后的裸对象键，限小写，排除 `web custom email card wx wa dt ks mail widget`。同一行出现的 K 值也保留在命中词中。
2. **K**：从 S 提取赋值给名称的双引号字符串，值须在词典内，名称匹配 `Channel|Platform|autoReply.*Marker|CapSMS|CapEmail|EventSource`，允许 `const` 和简单类型标注。得到 109 个符号名。对所有 Go 文件按单词边界回查符号并还原值。相同符号名的包作用域仍需查源码。
3. **N**：扩查平台英文名、中文名和标识符组合，例如 `Telegram`、`个人微信`、`ChannelQQ`、`SMSClient`。**D**：补查围绕 channel、platform、identify_code、account type 的谓词、比较、取值、查询和模板条件。N、D 是查漏线索。命中索引保留具体行号，供复查调用方、配置读取和无字面量的依赖。
4. 仅 S、W、B 的 L 和 K 进入逐行候选，合计 **2,256 行、383 个文件**，其中主应用 2,135 行、360 个文件。1,898 行落入人工清单区间，其余 358 行保留初筛提示：同形词 87、绑定或平台参数 80、字段或界面属性 79、界面或扩展常量 54、声明或模型 29、相邻业务 15、协议或业务值 14。提示按文本特征分配，不能用它证明某行存在或不存在路由。

## 3. 怎样数一处逻辑

从注册入口、条件、映射、固定参数向调用方和最终执行处核对。每组限定到一个文件、一个用途，可引用多个行段。一个 `switch` 的多个 `case`、同一张映射表、同一用途的多处固定赋值可合在一组；目的不同的校验与分派分列。每组只给一个主分类和一个场景号。编号由分类、场景号及该类在场景内的顺序组成。编号只在本版有效。

| 路由表分类 | 计入条件 | 如何使用 |
|---|---|---|
| P 直接判断 | 比较固定码或常量，或用固定集合、映射选择处理方式、资格、数据源、字段或默认分支 | 衡量直接分流，含准入和禁止路径 |
| H 间接判断 | 本处用专用谓词、注册表等的结果改变行为，固定范围在别处定义 | 与 P 合看调用点，避免只改定义 |
| F 固定参数 | 传固定目标、写入来源、指定协议或默认值 | 检查迁移时仍会写出什么 |
| R 登记 | 常量目录、预设、能力、适配器、发送器登记 | 核对类型与实现的归属 |
| D 动态依赖 | 用账号、渠道或规则字段查询、匹配或持久化 | 核对数据迁移和兼容层 |
| V 展示 | 标签、提示、统计投影 | 核对改名影响 |
| X 旁域 | 菜单、外部集成、业务属性等相邻语义 | 避免误改 |

两个表的 D 和 X 含义各自独立：扫描索引中 D 是检索方式、X 是目录范围；路由表中两者指人工判断的用途。P、H 统计的是静态决策点，不代表互相独立的业务流程数或运行频次。

| 范围 | P | P+H | P+H+F+R | 再含 D | 全部分类 |
|---|---:|---:|---:|---:|---:|
| 服务端 | 202 / 99 / 22 | 296 / 127 / 22 | 413 / 196 / 22 | 449 / 211 / 23 | 481 / 235 / 24 |
| Web | 15 / 5 / 4 | 15 / 5 / 4 | 42 / 19 / 6 | 44 / 21 / 7 | 65 / 36 / 12 |
| 主应用 | 217 / 104 / 22 | 311 / 132 / 22 | 455 / 215 / 22 | 493 / 232 / 23 | 546 / 271 / 24 |
| 独立扩展 | 7 / 5 / 1 | 7 / 5 / 1 | 24 / 20 / 1 | 26 / 21 / 1 | 31 / 24 / 1 |
| 三端 | 224 / 109 / 23 | 318 / 137 / 23 | 479 / 235 / 23 | 519 / 253 / 24 | 577 / 295 / 25 |

每格依次为**组数 / 去重文件数 / 去重场景数**。主应用直接判断中，200 组区间含 34 码之一，6 组仅含 `sagex`，11 组仅含 `in_app`。后两者保留在迁移范围内，分别涉及旧连接服务、站内通知。

## 4. 逐场景分布

P 按服务端、Web、扩展分列，其余列为三端合计。场景 07 的规则与选号有 16 组动态依赖，例如 `D07.02` 读取租户、渠道、账号和嵌套条件；只查 P、H 会漏掉这一类。场景 25 不计入路由数。

|场景|P 服务端|P Web|P 扩展|H|F|R|D|V|X|
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
|01 目录和就绪|8|0|0|2|0|11|6|3|0|
|02 别名归一|4|0|0|0|0|0|0|5|0|
|03 管理权限|5|1|0|25|0|1|0|2|0|
|04 建号与凭据|5|0|0|1|12|0|2|0|0|
|05 回调和事件键|17|0|0|2|15|4|3|1|0|
|06 桥身份和入站|14|0|0|5|5|0|2|0|0|
|07 规则与选账号|0|0|0|0|0|0|16|0|0|
|08 自动回复和恢复|24|0|0|1|2|0|1|0|0|
|09 技能与智能体绑定|3|0|0|0|9|1|0|0|0|
|10 会话及本地投递|6|0|0|3|11|0|1|0|0|
|11 发送与错误|7|0|0|13|11|8|0|0|0|
|12 结算回执和撤回|15|0|0|4|3|0|3|0|0|
|13 主动与批量触达|13|1|0|4|7|0|2|0|0|
|14 工具和账号健康|8|0|0|4|7|1|0|0|0|
|15 拒联限流与成本|4|0|0|0|3|0|0|0|0|
|16 卡片与统计|3|0|0|1|6|1|0|2|0|
|17 客户来源与身份|10|0|0|0|1|1|0|2|0|
|18 专属身份隔离|2|0|0|28|1|0|0|0|0|
|19 订单关联|5|0|0|0|1|0|0|0|0|
|20 线索挖掘|7|0|0|1|3|1|1|2|0|
|21 线索通知|18|5|0|0|4|2|1|3|0|
|22 员工通知|9|8|0|0|3|7|0|2|0|
|23 供应链通知|15|0|0|0|1|1|0|0|0|
|24 浏览器扩展|0|0|7|0|1|16|2|5|0|
|25 旁域|0|0|0|0|0|0|0|0|31|
|合计|202|15|7|94|106|55|40|27|31|

## 5. 逐码定位

两列数字均为**服务端 / Web / 扩展**。按命中词精确匹配原始码，不折叠别名；符号已还原为值。P 只表示区间内出现该码，不能据此推断一定放行或该码是唯一触发条件。一行或一组可出现多个码，**不能把各码相加**。例如 `email` 的候选还包含表单字段；`wecom` 的多处判断与员工通知接收地址有关。

| 原始码 | 候选行 | P 组数 | P 涉及场景号 |
|---|---:|---:|---|
| `douyin` | 112 / 11 / 14 | 52 / 1 / 4 | 01, 02, 03, 05, 06, 08, 09, 10, 11, 12, 13, 14, 15, 16, 17, 20, 21, 24 |
| `xiaohongshu` | 103 / 12 / 12 | 48 / 1 / 6 | 01, 02, 03, 06, 08, 09, 10, 11, 12, 13, 14, 15, 16, 17, 20, 21, 24 |
| `tiktok` | 82 / 11 / 15 | 38 / 0 / 4 | 01, 02, 05, 06, 08, 09, 10, 11, 13, 14, 15, 16, 17, 20, 21, 24 |
| `xianyu` | 81 / 9 / 12 | 38 / 0 / 4 | 01, 02, 03, 06, 08, 09, 10, 11, 13, 14, 15, 16, 17, 20, 21, 24 |
| `kuaishou` | 87 / 8 / 13 | 38 / 1 / 5 | 01, 02, 03, 06, 08, 09, 10, 11, 13, 14, 15, 16, 17, 20, 21, 24 |
| `jd` | 41 / 4 / 14 | 19 / 0 / 5 | 01, 02, 03, 06, 08, 09, 11, 13, 14, 15, 21, 24 |
| `bilibili` | 42 / 4 / 14 | 19 / 0 / 5 | 01, 02, 03, 06, 08, 09, 11, 13, 14, 15, 21, 24 |
| `weibo` | 41 / 6 / 13 | 19 / 0 / 5 | 01, 02, 03, 06, 08, 09, 11, 13, 14, 15, 21, 24 |
| `pdd` | 30 / 4 / 13 | 14 / 0 / 5 | 01, 02, 03, 06, 08, 09, 11, 13, 15, 21, 24 |
| `taobao` | 24 / 5 / 7 | 9 / 0 / 3 | 01, 02, 03, 06, 09, 11, 21, 24 |
| `douyin_shop` | 29 / 5 / 7 | 9 / 0 / 3 | 01, 02, 03, 06, 09, 11, 21, 24 |
| `kuaishou_shop` | 25 / 5 / 7 | 9 / 0 / 3 | 01, 02, 03, 06, 09, 11, 21, 24 |
| `shopee` | 21 / 4 / 7 | 8 / 0 / 3 | 01, 02, 06, 09, 11, 21, 24 |
| `walmart_us` | 20 / 4 / 7 | 8 / 0 / 3 | 01, 02, 06, 09, 11, 21, 24 |
| `personal_wx` | 58 / 4 / 0 | 32 / 0 / 0 | 01, 02, 03, 06, 08, 09, 11, 13, 14, 15, 17, 18, 21 |
| `qq` | 73 / 5 / 0 | 32 / 0 / 0 | 01, 02, 03, 04, 05, 06, 08, 09, 11, 12, 17, 20 |
| `wecom_listener` | 19 / 1 / 0 | 14 / 0 / 0 | 03, 06, 08 |
| `wecom` | 201 / 36 / 0 | 112 / 10 / 0 | 01, 02, 03, 04, 05, 06, 08, 09, 11, 12, 13, 14, 15, 17, 20, 21, 22, 23 |
| `wecomcs` | 54 / 7 / 0 | 30 / 1 / 0 | 01, 03, 04, 05, 06, 08, 12 |
| `telegram` | 167 / 30 / 0 | 92 / 10 / 0 | 01, 02, 03, 04, 05, 06, 08, 09, 12, 13, 14, 15, 17, 19, 20, 21, 22, 23 |
| `feishu` | 162 / 34 / 0 | 86 / 10 / 0 | 01, 02, 03, 04, 05, 06, 08, 09, 11, 12, 13, 14, 15, 17, 20, 21, 22, 23 |
| `whatsapp` | 103 / 11 / 0 | 42 / 1 / 0 | 01, 02, 04, 05, 06, 08, 09, 11, 12, 13, 14, 15, 17, 20 |
| `dingtalk` | 65 / 9 / 0 | 24 / 1 / 0 | 02, 03, 04, 05, 06, 11, 13, 14, 15, 21 |
| `wechat` | 65 / 6 / 0 | 31 / 0 / 0 | 01, 02, 03, 04, 05, 06, 09, 10, 11, 13, 17, 20, 21 |
| `weixin` | 27 / 1 / 0 | 18 / 0 / 0 | 01, 02, 03, 06, 09, 14, 15, 17, 20, 21 |
| `onebot` | 25 / 0 / 0 | 10 / 0 / 0 | 01, 03, 04, 05, 06 |
| `slack` | 27 / 0 / 0 | 13 / 0 / 0 | 01, 04, 05, 06 |
| `wecombot` | 25 / 0 / 0 | 11 / 0 / 0 | 01, 04, 05, 06 |
| `custom` | 33 / 15 / 0 | 9 / 0 / 0 | 01, 04, 05, 06 |
| `sms` | 49 / 7 / 0 | 20 / 1 / 0 | 01, 06, 13, 14, 15, 20, 21 |
| `email` | 183 / 31 / 0 | 26 / 1 / 0 | 01, 06, 09, 13, 14, 15, 17, 20, 21 |
| `web` | 32 / 9 / 0 | 18 / 0 / 0 | 03, 10, 12, 13, 14, 17, 18, 20, 21 |
| `web_embed` | 36 / 5 / 0 | 16 / 0 / 0 | 02, 03, 06, 10, 12, 17, 18, 20, 21 |
| `card` | 29 / 17 / 18 | 7 / 1 / 0 | 13, 14, 15, 21 |

## 6. 复验方法和结论边界

在产品仓根目录执行以下只读命令，复算三表的行数、关联和分组统计。它只依赖随文清单。在对应仓查看原始证据时使用 `git show <基线提交>:<仓内路径>`；例如在产品仓执行 `git show 5ec6ea732:user-server/internal/service/outbound_lifecycle.go | sed -n '172,194p;237,240p'`。复核新版本时先对照基线差异，再追查受影响的调用方与配置，不能把旧行号直接套在新版本上。

```sh
python3 - <<'PY'
import csv
from collections import Counter, defaultdict
from pathlib import Path

def read_table(name):
    path = Path('docs/superpowers/specs') / f'2026-12-23-account-routing-{name}.tsv'
    with path.open(encoding='utf-8', newline='') as stream:
        return list(csv.DictReader(stream, delimiter='\t'))

def expand(intervals):
    if intervals == '-':
        return
    for part in intervals.split(','):
        bounds = [int(value) for value in part.split('-')]
        assert 0 < bounds[0] <= bounds[-1]
        yield from range(bounds[0], bounds[-1] + 1)

scan, hits, routes = map(read_table, ('scan', 'hardcodes', 'routes'))
assert len(scan) == len({row['路径'] for row in scan}) == 8017
assert len(routes) == len({row['编号'] for row in routes}) == 577
indexed = {(row['路径'], line, column[0]) for row in scan if row['范围'] in 'SWB'
           for column in ('L字面行', 'K符号行') for line in expand(row[column])}
assert len(indexed) == len(hits) == 2256
assert indexed == {(row['路径'], int(row['基线行号']), row['来源']) for row in hits}
references = defaultdict(list)
for row in routes:
    for line in expand(row['基线行号']):
        references[row['路径'], line].append(row['编号'])
for row in hits:
    expected = references[row['路径'], int(row['基线行号'])]
    assert row['关联编号'] == (','.join(expected) or '-')
assert sum(row['关联编号'] != '-' for row in hits) == 1898
for area in ('S', 'W', 'SW', 'B', 'SWB'):
    selected = [row for row in routes if row['范围'] in area]
    print(area, Counter(row['分类'] for row in selected))
    for kinds in ('P', 'PH', 'PHFR', 'PHFRD', 'PHFRDVX'):
        group = [row for row in selected if row['分类'] in kinds]
        print(kinds, len(group), len({r['路径'] for r in group}), len({r['场景号'] for r in group}))
PY
```

静态检索可能漏掉跨行拼接、反射、运行时注入、第三方调用和未入词典的别名；行级匹配也会收进同名字段、日志或协议文本。没有命中不能证明行为不存在。路由清单是按上述口径核出的定位结果，人工分组须结合源代码复判。租户自建值、历史脏数据、任务存量、在线客户端及真实收发结果均需另行核验。上线前还要按方案核对存量映射、影子决策差异和外部回执。
