# HiveMtk 密钥轮换策略

> **配套规则**: [MASTER_RULES.md](../standards/MASTER_RULES.md)

---

## 一、目的

定期轮换所有长期凭证，降低泄露风险。

---

## 二、轮换清单

> 本表的"环境变量名/存储位置"列在 2026-09-19 逐项对代码做过 `grep` 核对：
> 原表写的 `MERCHANT_HMAC_KEY` 在 `user-server` 全仓 0 命中（真实键名是 `MERCHANT_API_SECRET`，
> 且不在数据库而在 `.env`），已按实测更正。

| 密钥 | 环境变量 | 频率 | 存储位置（实测） |
|------|----------|------|----------|
| JWT 签名（用户端） | `USER_JWT_SECRET` | 90 天 | 根 `.env` **与** `user-server/.env`（后者覆盖前者，见二A.2） |
| JWT 签名（商户/平台侧） | `JWT_SECRET` | 90 天 | 各自服务目录的 `.env` |
| 商户 HMAC | `MERCHANT_API_SECRET` | 180 天 | `.env`（user 与 platform 两侧必须同值）；仅平台集成开启时参与出站签名 |
| 字段加密 | `FIELD_ENCRYPTION_KEY` | 180 天 | `.env` 或 `/run/secrets`（见第六节）；重加密边界见 §4.3 |
| 数据库密码 | `POSTGRES_PASSWORD` | 180 天 | `.env` + `user-server/.env` + `assetdpo/.env`(`HIVE_DB_PASSWORD`)，同一个 role |
| Redis 密码 | `REDIS_PASSWORD` | 365 天 | `.env` + `redis.conf` |

> 本表原来还有一行「平台授权签名 `PLATFORM_LICENSE_SECRET`｜180 天」。2026-09-21 复核：
> user-server 与 platform-server 两侧生产代码都**没有任何读取点**（字面量 grep 零命中，
> `scripts/check-env-coverage.py` 数到的 180 个「生产代码读取键」里也没有它），授权流程下线后它不再是在用凭证，
> 因此从轮换表里删掉。它**仍留在下面的泄露面表**里——值进过公开仓历史，这件事不因为代码不再读它而消失；
> `scripts/rotate-secrets.sh` 的 `license` 行同样保留（那张表是泄露取证登记，不是"在用凭证清单"）。
>
> 2026-09-22 实测补记：`.env` 里的 4 行 `PLATFORM_LICENSE_SECRET`（`hivemtk/.env` 同文件重复键两处、
> `hivemtk-platform/.env`、`hivemtk-platform/platform-server/.env`）已删除。删除前先跑
> `--dry-run license`，脚本按"写后校验失败…未全部更新"退 1——它把"键根本不存在"当成了"写进去没生效"，
> 于是 `--all-burned` 会因这条已下线凭证永久红。`scripts/rotate-secrets.sh` 已改为先探测落点是否真的有这个键：
> 无一处有则 warn+skip（退 0），写后校验只核"原本就有这个键"的落点。
> 改完复跑三腿：`--dry-run license` 退 0、`--dry-run merchant_hmac` 退 0 且印「备份 2 条」、
> `--dry-run --all-burned` 退 0（三条在用的照常轮换 + license 跳过）；
> 反向验证把 `write_key` 改成空操作后 `--dry-run merchant_hmac` 退 1 并逐个点名两个落点，
> 证明新校验仍有牙（真实 `.env` 全程只读，演练只写 `mktemp -d` 副本）。

---

## 二A、本机实测泄露面（2026-09-19，T-P0-05）

### 二A.1 判据与结果

判据不是"文件里还有没有"，而是"**公开仓的历史里能不能翻出来**"：

```bash
# 逐个真值在公开仓历史里做 pickaxe（只数命中提交数，不打印明文）。
# 81955cfc 是"清除跟踪文件明文"那次提交，它本身会因删除真值而被 pickaxe 命中，
# 所以以它的前一个版本为界来查，才等于"是否曾经公开暴露过"。
cd hivemtk
grep -E '^[A-Za-z0-9_]+=' .env | sort -u | while IFS='=' read -r k v; do
  case "$k" in *PASSW*|*SECRET*|*TOKEN*|*KEY*) ;; *) continue ;; esac
  [ ${#v} -ge 8 ] || continue
  printf '%-26s 曾公开命中=%s\n' "$k" "$(git log 81955cfc~1 --format=%h -S"$v" | wc -l | tr -d ' ')"
done
```

| 凭证 | 公开仓历史命中 | 本机是否正在用该值 | 结论 |
|------|---|---|---|
| `POSTGRES_PASSWORD`（用户库） | 9 个提交（最早 2026-07-23） | 是（`:8204` 进程 env 实测为该值） | 必须轮换 |
| `MERCHANT_API_SECRET` | 2 个提交（2026-07-31） | 是，且 **user/platform 两侧同值**＝共享密钥 | 必须轮换（两侧一起） |
| `PLATFORM_LICENSE_SECRET` | 3 个提交含该值（`89f34e78` 2026-07-31 与 `e1d0ca9c` 2026-08-01 写入 `.env-example`，`81955cfc` 2026-09-19 清除）；前两枚已在 `upstream/master`（GitHub）与 `gitee-upstream/master` 上＝**已公开** | 本机侧已从 4 处 `.env` 行中删除（2026-09-22），HEAD 树里 `git grep` 该值命中 0 | 无需"换新值"：它不再被任何代码读取。历史里那两枚提交只能靠改写历史或接受其公开；若你自建的平台端曾拿它做过签名校验，那侧按作废处理 |
| 平台库 `POSTGRES_PASSWORD` | 1 个提交（`user-server/tests/e2e/deep_lib.sh`，跨仓串味） | 是（`:8205`） | 必须轮换 |
| `USER_JWT_SECRET`（64 hex，根 `.env`） | 按上面那条例外口径数到 **4 个提交**；2026-09-24 换成 `--all` 全史口径复数是 **5 枚**（`81955cfc`、`e1d0ca9c`、`89f34e78` 在 `scripts/bootstrap.sh`，`1ad16437`、`c8dd2d52` 在 `user-server/tests/asset_market_regression_test.sh`），五枚**逐笔 `git merge-base --is-ancestor <sha> ef11d048` 皆真** ⇒ 全在已推公开的 master 链上 | **是**——本行原先写"否，真正在用的是 `user-server/.env` 里另一枚（57 字符）、该值 pickaxe 0 命中"，那句随 2026-09-24 订正作废（见下） | **必须轮换**（2026-09-24 已随 `jwt_user` 腿实转，旧值当场作废） |
| `REDIS_PASSWORD` / `TG_BOT_TOKEN` / `VISITOR_TOKEN_SECRET` / `MASTER_KEY` / `PLATFORM_ADMIN_PASSWORD` / `DS_API_KEY` | 0 | 是 | 未进过版本库，按常规周期轮换即可 |
| `QINIU_*` / `EMBEDDING_API_KEY` / `RERANK_API_KEY` / 邮箱口令 | — | `.env` 里为空值 | 未配置，无泄露面 |

两点反直觉结论，值得留档：

1. ~~**泄露的是"文件态"还是"运行态"要分开判**。已提交的 JWT 值本机根本没在用（被
   `user-server/.env` 覆盖），所以换它能带来的收益是零、代价是全员掉线~~ ⇒ **这条 2026-09-19 的判读是错的，2026-09-24 现测作废**：
   枚根 `.env` 的 64-hex `USER_JWT_SECRET` 与 `user-server/.env` 那枚 57 字符**同时被读**（`rotate-secrets.sh` 的 `jwt_user`
   落点登记为三处：根 `.env` 两处键 ＋ `user-server/.env` 一处），"被覆盖"只对同名键成立、不对不同文件成立。
   分文件态/运行态这个思路本身留着（它救过 `POSTGRES_PASSWORD` 那一行的判断），错在把"我没数落点"写成了"本机没在用"。
   教训：**"某值不再被使用"这类否证必须逐落点列清单**（文件 × 键 × 读取点），拿"同名键被覆盖"推整枚作废是省步骤。
   而看起来"只是本地开发库"的 `POSTGRES_PASSWORD` 却是运行态真值，且与部署机同源的概率高——这半句原样有效。
2. **跨仓串味**：私有 platform 库的口令是从 **公开** user 仓的 e2e 脚本里泄出去的。
   只扫"本仓自己的 .env 键"会漏掉这一类，因此 `check-secrets.sh` 的 A 项要求把
   相邻仓的 `.env` 也喂进来比对（`ENV_FILE=../hivemtk-platform/platform-server/.env bash scripts/check-secrets.sh`）。

### 二A.1-补 · 2026-09-24 复测：三条读数订正与一条半径声明

- **口径差异要写明**：上面那段命令拿 `81955cfc~1` 做上界（"清除跟踪文件明文之前是否曾公开"），
  而轮换实排拿 `git log --all` 数全史。同一枚值两个数并不矛盾（64-hex JWT：界内 **4**／全史 **5**），
  但表里若不写"这个数是哪个口径数出来的"，下一次复算就会把差异读成"有一次数错了"。⇒ 表内现已逐行带口径。
- **`--all` 与祖先判定**：那 5 枚提交（`81955cfc`／`e1d0ca9c`／`89f34e78`／`1ad16437`／`c8dd2d52`）
  对已推公开顶点 `ef11d048` 逐笔跑 `git merge-base --is-ancestor` 皆退 0 ⇒ "已公开"不是推断而是判据。
- **克隆也是落点**：本轮按值反查登记时发现同一枚 64-hex 值同时存在于 `hivemtk/.env` 与
  `r45-batt/.env`（另一枚 57 字符在 `hivemtk/user-server/.env` 与 `r45-lane/user-server/.env`）。
  影子克隆会带走 `.env`（它未被跟踪，但 `cp -R`/`clone --shared` 之后仍在磁盘上），
  所以"扫几个 `.env`"的对象集合必须是**整台机器**而不是每个仓一份 ⇒ 轮换后必须连克隆一起复测（本轮由 `mask_pristine.py` 的掩码扫描覆盖）。
- **`license` 腿不是"幻影腿"**：曾判定 `rotate-secrets.sh` 会为已下线的 `PLATFORM_LICENSE_SECRET`
  "报已轮而零写入"，复测否证——既有路径本来就是逐落点 `read_key`，全空则 warn+skip 且退 0，
  实测输出 `license：所有落点都已无此键 —— 该凭证已随功能下线，无需轮换`。守卫未新增（详见脚本头 订正②）。
  它仍标 `burned`：泄露事实不随代码下线而消失。

### 二A.2 处置状态（2026-09-19 用户拍板 → 2026-09-24 改拍）

- 已做：清除跟踪文件里的明文（`81955cfc`）+ 上防复发闸门 `scripts/check-secrets.sh`。
- ~~**暂不做：口令轮换与 git 历史改写**（F1 决策：暂不处置）~~ ⇒ **2026-09-24 用户改拍【全转】并授权执行**：
  登记表内四条可自转腿（`db_user`／`db_platform`／`merchant_hmac`／`jwt_user`）已实转，旧值当场作废；
  超管口令走 `scripts/rotate-admin-password.sh`；`license` 腿按上面的实测路径 warn+skip（零写入）。
  外部服务签发的那批（TG／DS／深言系各家 LLM／`GEO_DB_DSN`）**仍需在对方控制台吊销后另行替换**，脚本代不了。
  轮换工具仍默认拒绝执行，需人工显式授权：`ROTATE_AUTHORIZED=1 bash scripts/rotate-secrets.sh --all-burned`。
- 不改历史的理由（记录在此，避免下次重新论证）：这些值已经公开可查，改写只是把"可查"变成
  "不可查"，而**轮换是把"可用"变成"不可用"**——只有后者能真正终止泄露的价值；
  同时 `filter-repo` 会作废所有既有克隆与 CI 缓存，收益为零、代价为共享现场破坏。
  标准处置顺序即"rotate, don't erase"。⇒ 09-24 的实转正是按这条顺序做的，本段结论未变。
- 已订正（2026-10-23）：顶层 `scripts/bulk_seed.py` 与 `hivemtk/scripts/bulk_seed.py` **均已改为只从环境取口令**
  （`POSTGRES_PASSWORD` / `HIVEMTK_DB_PASSWORD` / `PGPASSWORD`，缺则 `sys.exit`），不再含明文；
  历史明文已于 `81955cfc` 清除。本节此前"顶层那份仍含同一枚明文"的说法已过期。

### 二A.2-补 · 2026-11-16 审计新增泄漏：`.merchant_api_secret.bak-20261018`（裸值文件形状）

| 项 | 读数 |
|---|---|
| 泄漏载体 | `user-server/config/.merchant_api_secret.bak-20261018`，单行 48 位 hex（无键名裸值） |
| 入库提交 | `974236ed`（2026-10-18，feat(user-web): 集成 driver.js 新手引导——`git add -A` 误扫 config/ 备份文件） |
| 公开判据 | `git log --all -S<值>` 全史命中 **1 枚提交**；`git merge-base --is-ancestor 974236ed master` 退 0 ⇒ 在已推双远端的 master 链上（口径：`--all` 全史 + 祖先判定，同二A.1） |
| 与既有台账关系 | 该值 48 位、2026-10-18 生成，**晚于** 09-24 merchant_hmac 实转 ⇒ **不在既有 burned 覆盖内**；现行 `config/.merchant_api_secret`（64 位，2026-10-25）是另一枚值。旧 48 位值是否已随 10-25 换代在平台侧作废，**待平台侧实测**（走 user-server 代理端点验证，禁手工复算 HMAC） |
| 已做（本轮 2026-11-17） | ① `git rm` 该文件（运行时消费者只读 `.merchant_api_secret` 精确名、无 glob，零功能影响）；② `check-secrets.sh` 新增 **B+ 裸值文件段**（嫌疑名单按文件名形状圈定 + 整行精判，gitignored 本地密钥不进候选面），反向测试 L11/L12/L13 三格落地 |
| **闭环（2026-11-17 实测：已无在用方，无需轮换）** | 全部凭证落点逐一实测：本地 `.env` / `user-server/.env` / `config/.merchant_api_secret` / `config/platform.yaml` **0 命中**；生产机 `user-server/.env` / `platform-server/.env` **0 命中**（SSH 实测，只出计数不回显值）；生产现行 `MERCHANT_API_SECRET` 为 64 位、user/platform 两侧同值（=10-25 换代后的新值）。平台侧为单值共享密钥（config/platform.yaml `secret: "\${MERCHANT_API_SECRET}"`，无历史值接受面）⇒ 泄漏的 48 位值**全网无任何接受方**，"可用性"已天然归零。按 license 腿先例（"已随功能下线，无需轮换"）登记为**已闭环**，不再执行 merchant_hmac 轮换（轮换只换符号、不减风险面） |
| pickaxe 口径（2026-11-17 复核） | `git log --all -S<值>` = **2 枚提交**：974236ed（加）+ a56db231（删）——删除 diff 的 `-<值>` 行属 pickaxe 语义，非新暴露面（该值自 974236ed 起已公开，任何持仓者早已可得）；HEAD 工作树 0 命中；a56db231 提交 MESSAGE 0 命中；本台账 0 命中（值本体从未抄进台账）。双远端可见性实测：GitHub **PUBLIC**、Gitee **PUBLIC**（匿名 HTTP 200）⇒ 泄漏面确为公网，"无在用方"结论是唯一真闭环 |
| 不改历史 | 理由同二A.2：该值已公开可查且已无在用方，改写历史只是把"可查"变"不可查"、代价为共享现场破坏；"rotate, don't erase" 在本例的终态=轮换目标天然达成（值已死） |

### 二A.2-补2 · 2026-11-30 审计新增泄漏：SQL 种子里的生产 merchant_key、第三方 appKey 与商户主体名称（T-P0-0023 / F-S169-01）

| 项 | 读数 |
|---|---|
| 泄漏载体 | `hivemtk/scripts/import_website_faq.sql` 修复前第 3 行（第三方 appKey）与第 20–22 行（生产 merchant_key、商户主体名称）；全部写在注释里，不参与 SQL 执行 |
| 公开判据 | 文件自 `0df8edfe2`（2026-10-22）起入仓；同一枚 merchant_key 的完整值还出现在相邻平台仓的生产回归记录 `hivemtk-platform/router-list.online.md:59-66`（该仓记录的是生产商户钱包/订阅实测），据此按**仍在用**处理，直到平台侧确认轮换完成 |
| 同值扩散面 | 第三方 appKey 另见 `hivemtk/website/public/widget-init.js:7` 与 `hivemtk/website/README.md:13`（官网浮标的前端配置，按设计随静态站点下发）；merchant_key 在本仓除该 SQL 文件外未见第二处，但相邻平台仓的 `router-list.online.md` 仍含完整值（非本仓，本轮未改动，轮换后应一并清理） |
| 本任务已做 | ① `hivemtk/scripts/import_website_faq.sql` 删除三处字面量，改为只接受运行时的 `tid`/`aid`（缺失即 `\warn` + `\quit 2`，无默认值），本脚本不读取也不落盘 merchant_key/appKey；② 新增 `scripts/check-sql-secrets.py` 静态闸（已知凭证格式 / 敏感字段字面量 / 高熵引号串），接入 `make audit` 与 `.github/workflows/secret-patterns.yml`；③ 反向测试 `scripts/check-sql-secrets.test.sh`（8 格：种入假值必红、干净 SQL 必绿、红因不吐值） |
| **仍需 owner 执行（本任务不代做）** | ① **轮换 merchant_key**：在平台库/平台控制台为该商户签发新 key，并同步所有读它的部署（旧 key 当场作废后，旧值在任何历史里都不再可用）；② **轮换/重签 appKey**：由浮标所属第三方应用/平台侧重新签发，更新 `website/public/widget-init.js` 与 `website/README.md` 后重新发布官网（该值随静态页公开，不能当作秘密长期复用）；③ 轮换后按“旧值被拒 + 新值可用”双验：平台商户接口用旧 key 必须 401/403，官网浮标用新 appKey 必须能建立会话 |
| 不改历史 | 本轮**不**改写 git 历史、不强推、不 `filter-repo`。理由同二A.2：值已在公开历史里，改写只把“可查”变“不可查”，而轮换才能把“可用”变“不可用”；且会作废既有克隆与 CI 缓存。处置顺序仍是 **rotate, don't erase** |
| 防复发边界 | 新闸只覆盖 `*.sql`。`website/` 的前端配置、`.env`、容器 env 仍由既有 `check-secrets.sh` / `check-secret-containment.py` / gitleaks 分层覆盖；前端 appKey 的最终处置（继续公开但限权，或改由后端签发短期 token）需要产品与平台侧决策，不在本 SQL 闸的判据内 |

### 二A.3 为什么这些脚本命令不能手敲

一次轮换要同时落到 4 个 `.env`、1 次 `ALTER USER`、2 个运行中服务的重启。少做任何一步，
得到的是"配置文件与真实口令漂移"的状态——表现为上千条测试假红而不是显式报错
（2026-09-18 实际踩过）。所以要么全做、要么不做，用 `scripts/rotate-secrets.sh`：
它在切口令前检测并发测试/灌数作业并拒绝（互斥），写后逐键校验重复键全部更新，
`ALTER` 前后备份旧值到仓外 `700` 目录（放仓内会被自家闸门判为泄露），
失败可用 `--rollback <备份目录>` 一步退回。

---


## 三、轮换流程

### 3.1 准备阶段

```bash
# 1. 生成新密钥
openssl rand -hex 32

# 2. 备份当前配置（备份文件不要放进仓内：check-secrets.sh 会按工作区内容扫，仓内副本即视为泄露）
cp .env /tmp/env.backup.$(date +%s)

# 3. 通知相关人员（同一套口令被几个服务读，见二A.1 表格的"存储位置"列）
```

### 3.2 执行轮换

日常一律走脚本，下面的手工命令是"脚本不可用时的等价步骤"，且必须整组做完：

#### JWT 密钥 (90天)

```bash
# 1. 先确认"线上实际用的是哪一枚密钥"——根 .env 与 user-server/.env 都有 USER_JWT_SECRET，
#    后加载的覆盖先加载的；改了没在用的那枚，等于没换。做法：拿一个真 token，逐个候选验签。
#    覆盖关系由"怎么起的"决定，不是由文件内容决定：`make dev` 走 air，而 `.air.toml:8`/`:13`
#    只 `set -a; . ../.env`（即仓库根那一份），所以 air 拉起的进程读不到 user-server/.env；
#    下面 §3.2 第 2 步那种手工 nohup 重启才会再 source 一次 user-server/.env 并覆盖掉根值。
#    因此"哪枚生效"是一次**进程级**观测（本文 :166 那行 2026-09-19 的实测结论只属于当时那个实例），
#    每次轮换前照下面的方法现验，别沿用旧结论。
set -a && . .env && set +a
TOKEN=$(curl -s -X POST http://127.0.0.1:8204/api/auth/login -H 'Content-Type: application/json' \
  -d '{"username":"'"${HIVEMTK_ADMIN:-e2e_admin}"'","password":"'"$HIVEMTK_ADMIN_PASS"'"}' \
  | python3 -c 'import sys,json;print(json.load(sys.stdin)["data"]["token"])')
python3 - "$TOKEN" "$(awk -F= '/^USER_JWT_SECRET=/{print $2; exit}' .env)" \
                   "$(awk -F= '/^USER_JWT_SECRET=/{print $2; exit}' user-server/.env)" <<'PY'
import sys, hmac, hashlib, base64
h, p, s = sys.argv[1].split('.')
for i, secret in enumerate(sys.argv[2:], 1):
    sig = base64.urlsafe_b64encode(hmac.new(secret.encode(), f"{h}.{p}".encode(),
                                            hashlib.sha256).digest()).rstrip(b'=').decode()
    print(f"候选{i}: {'✅ 这就是线上生效的签名密钥' if sig == s else '❌ 不匹配（改它不会生效）'}")
PY
#   ↑ 2026-09-19 实测：候选1（根 .env）❌ 不匹配，候选2（user-server/.env）✅ 生效

# 2. 改对应那枚 .env 的值（新旧两份都建议留注释一行，便于回滚），然后重启服务：
#    user-server 不是 compose 服务（docker-compose.yml 里只有 mtk-postgres / mtk-redis），
#    本地是裸进程，env 只在启动时读一次，不重启等于没换
kill "$(lsof -nP -tiTCP:8204 -sTCP:LISTEN | head -1)"
( cd user-server && set -a && . ../.env && [ -f .env ] && . ./.env && set +a \
  && nohup ./bin/user-server >> /tmp/user-server.log 2>&1 & )

# 3. 正向验证：新 token 能过鉴权
TOKEN=$(curl -s -X POST http://127.0.0.1:8204/api/auth/login -H 'Content-Type: application/json' \
  -d '{"username":"'"${HIVEMTK_ADMIN:-e2e_admin}"'","password":"'"$HIVEMTK_ADMIN_PASS"'"}' \
  | python3 -c 'import sys,json;print(json.load(sys.stdin)["data"]["token"])')
curl -s -o /dev/null -w '新token=%{http_code}\n' -H "Authorization: Bearer $TOKEN" \
  http://127.0.0.1:8204/api/auth/current-user          # 期望 200

# 4. 反向验证（这一步才是"换成功"的证据；只验正向不足以说明旧密钥已失效）
curl -s -o /dev/null -w '伪造/旧token=%{http_code}\n' \
  -H "Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.notarealsig" \
  http://127.0.0.1:8204/api/auth/current-user          # 期望 401（2026-09-19 实测 401）
```

#### 数据库密码 (180天)

```bash
# 角色名是 admin（不是 hivemtk；容器 POSTGRES_USER=admin），宿主端口 8232 → 容器内 8202
NEW=$(openssl rand -hex 24)
docker exec mtk-postgres sh -c "PGPORT=8202 psql -U admin -d postgres -c \"ALTER USER admin WITH PASSWORD '$NEW'\""

# 三个读同一 role 的文件要同步（漏一个就是"口令漂移"，表现为测试大面积假红而非显式报错）
#   hivemtk/.env POSTGRES_PASSWORD（同文件内有重复行，两条都要改）
#   hivemtk/user-server/.env POSTGRES_PASSWORD
#   assetdpo/.env HIVE_DB_PASSWORD
# 平台库是另一个容器/另一个口令：mtk-platform-postgres，容器内端口 8201

# 校验：新口令连得上、旧口令连不上
psql -h 127.0.0.1 -p 8232 -U admin -d user_db -c 'select 1'   # 输旧口令应失败，新口令应成功

# 再按 3.2 的重启方式拉起 user-server
```

#### Redis 密码 (365天)

```bash
redis-cli -a "$OLD" CONFIG SET requirepass "$NEW"   # 运行时生效
# 同步 .env 的 REDIS_PASSWORD 与 redis.conf 的 requirepass，然后重启读它的服务
```

### 3.3 验证

```bash
curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8204/health    # 200（含 Redis/DB 依赖检查）
curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8204/healthz   # 200（仅存活）
tail -50 /tmp/user-server.log | grep -i error
python3 scripts/api_verify_full.py      # 三端四维度验收，见 CLAUDE.md 的 API 测试验收规则
```

---

## 四、紧急轮换（密钥已泄露）

口令已经在公开历史里 = 已泄露，处理顺序是**先终止可用性（轮换），再考虑可查性（改历史）**：

```bash
# 1. 用一条命令把"曾公开命中"的集合全换掉（会改 4 个 .env + ALTER + 重启，见二A.3）
ROTATE_AUTHORIZED=1 bash scripts/rotate-secrets.sh --all-burned

# 2. 校验
bash scripts/check-secrets.sh
python3 scripts/api_verify_full.py

# 3. 失败回退
bash scripts/rotate-secrets.sh --rollback <脚本打印的备份目录>
```

`git filter-repo` + 强推**不是**本场景的推荐动作，理由见二A.2。
部署机（如 `hiveuser.*`）不会因本机轮换而变安全：同名凭证要在部署侧各自轮换一遍，
且部署侧轮换后本机的旧值才算彻底失效。

### 4.3 字段加密密钥（FEK）重加密：当前不可自动化

`FIELD_ENCRYPTION_KEY` 变更后，既有 `enc:v1:` 密文无法解密，必须先把存量行重加密、
校验 100% 完成后再切换。仓内目前**没有**接线并验证过的批量重加密工具：

- `scripts/ops/rotate-field-encryption.sh` 是**计划输出（plan-only）**：默认只打印步骤，
  不连接数据库、不改数据；`--execute` 会显式拒绝并以非 0 退出。
- 该脚本**不会**修改、删除或重命名任何加密列。旧骨架里的「删旧列、改名全 NULL 新列、
  同轮删备份」步骤已移除；在重加密未满 100% 时执行它们会丢失密文。
- 脚本内置的 `customer.phone_encrypted` 等列名来自 2026-08 历史骨架，**尚未与当前
  user-server schema 核对**；真正接线前必须替换为实际 FEK 列清单并重新评审。

真实切换的前置条件（全部满足后才允许单独执行）：重加密工具已接线并有失败重试；
`SELECT count(*) ... WHERE col IS NOT NULL AND col_new IS NULL` 为 0；备份表已做恢复演练；
DBA + SRE 双人审批。

备份表清理必须单独执行，不能与轮换同轮：

```bash
PURGE_AUTHORIZED=1 bash scripts/ops/rotate-field-encryption.sh \
  --purge-backup --column customer.phone_encrypted \
  --backup-table customer_fek_backup_20260101_000000
```

脚本先校验表名形状、备份表时间戳距今至少 30 天（T+30d）、备份表只有 `id`/目标列两列、
线上与备份总行数一致、非 NULL 数一致、不存在「备份有值而线上为 NULL」的行、无 id 集合差异；
任一失败即退非 0 且不执行删除。只想看检查项时加 `--dry-run`（不连接数据库）。

---

## 五、检查命令

```bash
# 查看密钥文件权限
ls -la .env && chmod 600 .env
stat .env

# 防复发闸门：A 项按本机 .env 真值逐字节比对，B 项扫字面量赋值模式
bash scripts/check-secrets.sh
# 跨仓比对（本仓文件 vs 相邻仓的 .env 真值，用于抓"私有仓口令从公开仓泄露"这类串味）
ENV_FILE=../hivemtk-platform/platform-server/.env bash scripts/check-secrets.sh
```

---

## 六、/run/secrets 文件注入（OPT-SEC-08）

除 `.env` / 容器 env 外，user-server 支持从**挂载卷文件**读取密钥（Vault / KMS /
ExternalSecrets 通常以文件或卷形态分发密钥），实现位置
`user-server/internal/secrets/fileloader.go`，启动流程：

```
secrets.LoadFiles(dir)   →   secrets.InitFromEnv()   →   AES-256-GCM 就绪
   文件注入 env                从 env 取 MASTER_KEY
```

`dir` 取值：环境变量 `HIVEMTK_SECRETS_DIR` 非空时用之，否则默认 `/run/secrets`。
目录不存在时静默跳过（返回 0），不影响本地开发与 compose 部署。

### 6.1 文件格式约定

| 扩展名 | 规则 | 示例 |
|--------|------|------|
| `*.txt` | 文件名去扩展名 = 变量名，文件首行非空内容 = 值 | `/run/secrets/MASTER_KEY.txt` → `MASTER_KEY` |
| `*.env` | 标准 `KEY=VALUE` 逐行；`#` 注释；支持 `export` 前缀与包裹引号 | `/run/secrets/hivemtk.env` |

其他扩展名文件与子目录一律忽略。

### 6.2 优先级

**已显式设置的 env 优先，文件不覆盖**。即：

```
容器 env / -e 参数  >  /run/secrets/*.txt|*.env 文件  >  未设置
```

便于临时轮换验证：`docker run -e MASTER_KEY=<新值>` 即可覆盖挂载文件内容，无需改镜像。

### 6.3 Kubernetes Secret 挂载示例

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: hivemtk-secrets
  namespace: hivemtk
type: Opaque
stringData:
  # key 名带扩展名，挂载后即为 fileloader 可消费的文件名
  MASTER_KEY.txt: "<32+ 字节主密钥>"
  hivemtk.env: |
    JWT_SECRET=<jwt-secret>
    FIELD_ENCRYPTION_KEY=<fek>
```

Helm chart 已内建该挂载（`deploy/helm/hivemtk`，`secrets.enabled=true` 时把
`secrets.name` 指向的 Secret 只读挂载到 `secrets.mountPath`，默认 `/run/secrets`）：

```bash
kubectl -n hivemtk create secret generic hivemtk-secrets \
  --from-file=MASTER_KEY.txt=./MASTER_KEY.txt \
  --from-file=hivemtk.env=./hivemtk.env

helm upgrade --install hivemtk ./deploy/helm/hivemtk \
  --set secrets.enabled=true \
  --set secrets.name=hivemtk-secrets
```

挂载路径自定义（如非只读 root 环境）：在 `values.env` 追加
`{ name: HIVEMTK_SECRETS_DIR, value: /etc/hivemtk/secrets }` 并同步 `secrets.mountPath`。

### 6.4 轮换操作

```bash
# 1. 更新 Secret（滚动触发 Pod 重建）
kubectl -n hivemtk create secret generic hivemtk-secrets \
  --from-file=MASTER_KEY.txt=./MASTER_KEY.new --dry-run=client -o yaml | kubectl apply -f -

# 2. 确认注入生效（启动日志应出现 "[secrets] 从 /run/secrets 注入 N 个密钥环境变量"）
kubectl -n hivemtk logs deploy/hivemtk-user-server | grep '\[secrets\]'

# 3. MASTER_KEY 轮换后需按 §4.3 的边界处理存量密文（当前无自动化重加密工具）
```

> 注意：`MASTER_KEY` 变更后，数据库中既有 `enc:v1:` 密文无法解密；`api_logs`
> 类日志字段读取出口会原样返回密文（不报错），LLM provider 类字段将以空 key 显式失败。
> 生产轮换需配合一次性重加密任务；该任务当前没有自动化实现，边界见 §4.3。

---

## 七、参考

- NIST SP 800-57: Key Management
- OWASP Cryptographic Storage Cheat Sheet
