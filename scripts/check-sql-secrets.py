#!/usr/bin/env python3
"""SQL 明文凭证静态闸 —— 防止种子/迁移把生产密钥、第三方 appKey、私钥等写回仓库。

为什么需要它（T-P0-0023 / F-S169-01）：
`scripts/import_website_faq.sql` 曾在注释里提交过生产 merchant_key、官网浮标的
第三方 appKey 和商户主体名称。该文件不参与任何自动化路径，CI 也没有 SQL 扫描面，
所以这类值可以在仓里躺数月而无人拦截。本闸把"SQL 里不得出现明文凭证"变成
每次 `make audit` 与 CI 都跑的机械判据。

判据（任一命中即 rc=1）：
  A. 已知凭证格式：PEM 私钥块、AWS AKIA、GitHub ghp_/github_pat_、Slack xox*、
     OpenAI sk-、Google AIza、JWT 三段式、带口令的数据库 URL。
  B. 敏感字段赋值：merchant_key / app_key / api_key / *_secret / *_token /
     password / private_key 等字段后跟 `=` `:` `=>` 或空白，且值不像 SQL 类型、
     psql 变量（`:'x'` / `$1`）、占位符或小写标识符，而像真实凭证
     （≥12 字符、同时含字母与数字、Shannon 熵 ≥3.2）。
  C. 高熵字面量：独立引号串，字符集为凭证常用字符（字母数字 `_+/=@#-`），
     同时含大写、小写、数字，熵 ≥3.7，且不是 `seed-`/`test-`/模型名等已知夹具。
  D. 裸高熵 token：不跟字段名、也不加引号的 24–64 位字母数字串，大小写与数字齐全、
     熵 ≥4.3（CamelCase 标识符约 4.0，随机密钥约 4.7–4.9），用于兜住
     "生产密钥：<32 位>" 这类注释写法。

设计口径（与 scripts/check-secrets.sh 一致）：
  - 命中只打印 `文件:行号`、规则名与值长，**绝不打印字面量本体**。这道门的输出会进
    终端回滚、CI 日志和取证日志，打印原文等于把密钥复制到更公开的位置。
  - 扫描面 = 参数给的路径（文件或目录，只取 `*.sql`）；未给参数时走
    `git ls-files --cached --others --exclude-standard -z`，即"已跟踪 + 未跟踪但未忽略"，
    这样刚新建、尚未提交的 SQL 也会被扫到。
  - rc=0 干净；rc=1 有命中；rc=2 门没跑起来（没有 SQL 文件 / git 列面失败 / 参数坏）。
    2 与 1 必须分开：2 是"这一维没跑过"，把它读成绿就是假绿。
  - `--self-check` 只喂内存夹具，证明各条判据各自能开火、干净 SQL 不误伤，
    **不在工作树里造任何文件**。

执行入口：
  - 本地 / CI：`python3 scripts/check-sql-secrets.py`
  - `make audit` 已接入；`.github/workflows/secret-patterns.yml` 同时跑本脚本与
    `scripts/check-sql-secrets.test.sh`（后者是种入/摘除探针的反向测试）。
"""

from __future__ import annotations

import argparse
import math
import re
import subprocess
import sys
from collections import Counter
from pathlib import Path

# Windows 控制台默认 cp936：若按本机编码输出，同一份 UTF-8 脚本在 Git Bash/CI 里
# 会变成乱码，Red 因里的文件名也跟着不可读。统一按 UTF-8 输出（本仓全树 UTF-8），
# 并允许替换无法编码的字符，避免闸自己抛 UnicodeEncodeError。
for _stream in (sys.stdout, sys.stderr):
    try:
        _stream.reconfigure(encoding="utf-8", errors="replace")  # type: ignore[attr-defined]
    except (AttributeError, ValueError):
        pass

REPO_ROOT = Path(__file__).resolve().parent.parent

# ── A. 已知凭证格式 ─────────────────────────────────────────────────────────
# 这些形状在任何位置出现都按凭证处理；不做"前后是不是键名"的推断。
KNOWN_PATTERNS: list[tuple[str, re.Pattern[str]]] = [
    ("PRIVATE_KEY", re.compile(r"-----BEGIN (?:[A-Z0-9]+ )?PRIVATE KEY-----")),
    ("AWS_ACCESS_KEY", re.compile(r"(?<![A-Za-z0-9])AKIA[0-9A-Z]{16}(?![A-Za-z0-9])")),
    ("GITHUB_TOKEN", re.compile(r"(?<![A-Za-z0-9])ghp_[A-Za-z0-9]{36}(?![A-Za-z0-9])")),
    ("GITHUB_PAT", re.compile(r"(?<![A-Za-z0-9])github_pat_[A-Za-z0-9_]{22,}")),
    ("SLACK_TOKEN", re.compile(r"(?<![A-Za-z0-9])xox[baprs]-[A-Za-z0-9-]{10,}")),
    ("OPENAI_KEY", re.compile(r"(?<![A-Za-z0-9])sk-[A-Za-z0-9]{20,}")),
    ("APP_KEY", re.compile(r"(?<![A-Za-z0-9])ak_[A-Za-z0-9]{16,}")),
    ("GOOGLE_API_KEY", re.compile(r"(?<![A-Za-z0-9])AIza[0-9A-Za-z_-]{35}")),
    ("JWT", re.compile(
        r"(?<![A-Za-z0-9_-])eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}"
        r"\.[A-Za-z0-9_-]{10,}")),
    ("DB_URL_WITH_PASSWORD", re.compile(
        r"(?:postgres(?:ql)?|mysql|mongodb(?:\+srv)?)://[^\s:'\"@]+:"
        r"(?!(?:password|passwd|change_me|placeholder|your_password)\b)"
        r"[^\s'\"@]{4,}@", re.I)),
]

# ── B. 敏感字段名 ───────────────────────────────────────────────────────────
# 长词在前：`secret_key` 必须先于 `secret` 命中，否则后缀 `_key` 会被当成值的一部分。
SENSITIVE_KEY = re.compile(
    r"(?i)(?<![A-Za-z0-9_])("
    r"merchant[_-]?key|app[_-]?key|api[_-]?key|api[_-]?secret|"
    r"access[_-]?token|refresh[_-]?token|bot[_-]?token|signing[_-]?secret|"
    r"encoding[_-]?aes[_-]?key|aes[_-]?key|client[_-]?secret|secret[_-]?key|"
    r"private[_-]?key|password|passwd|secret|token"
    r")(?![A-Za-z0-9_])"
)

SQL_TYPE_WORDS = re.compile(
    r"(?i)^(?:varchar|character|char|text|bigint|int|integer|smallint|numeric|"
    r"decimal|real|double|boolean|bool|json|jsonb|uuid|timestamp|timestamptz|"
    r"date|time|bytea|serial|bigserial|inet|cidr|macaddr|array|default|null|"
    r"not|primary|unique|references|check|constraint)$"
)

PLACEHOLDER_MARKERS = (
    "change_me", "changeme", "placeholder", "your_", "example", "sample",
    "dummy", "redacted", "masked", "xxxx", "replace_me", "replace",
    "test_only", "for_test", "fake_", "fake-", "todo", "fixme", "_here",
    "{{", "${", "<", ">", "...",
)

# 值字符集：凭证常用字符，刻意不含空格、引号、中文，避免把 SQL 文本/说明当成值。
VALUE_RE = re.compile(r"[A-Za-z0-9_+/=@#.-]{8,}")

# ── C. 高熵字面量 ───────────────────────────────────────────────────────────
QUOTED_RE = re.compile(r"'([^'\n]{20,128})'")
CRED_CHARS_RE = re.compile(r"^[A-Za-z0-9_+/=@#-]+$")
# 裸 token fallback：不用引号、也不跟在字段名后的高熵串（如 "生产密钥：<32位>"）。
# 两侧必须是"非标识符/非凭证字符"的边界，且排除与 - _ / + = @ # . 相邻的片段，
# 否则会从 WeCom msgid 这类连字符串里切出一段误报。
BARE_TOKEN_RE = re.compile(r"(?<![\w/+=@#.\-])([A-Za-z0-9]{24,64})(?![\w/+=@#.\-])")
SAFE_LITERAL_PREFIX = re.compile(
    r"(?i)^(?:seed|test|demo|sample|example|uitest|mock|fake|dummy|"
    r"qwen|deepseek|llama|bge|gpt|hivemtk)[-_]"
)


def shannon(value: str) -> float:
    """Shannon 熵（bit/字符）。随机 32 位字母数字约 4.5–4.8，自然语言 <3。"""
    counts = Counter(value)
    n = len(value)
    return -sum((c / n) * math.log2(c / n) for c in counts.values())


def is_placeholder(value: str) -> bool:
    low = value.lower()
    if any(marker in low for marker in PLACEHOLDER_MARKERS):
        return True
    if low in {"null", "true", "false", "default", "none"}:
        return True
    # psql 变量 / 位置参数 / SQL 类型
    if value[:1] in {":", "$", "<", "{"}:
        return True
    if SQL_TYPE_WORDS.fullmatch(value):
        return True
    return False


def looks_like_secret(value: str) -> bool:
    """字段值是否像真实凭证（不看上下文）。"""
    if len(value) < 12 or is_placeholder(value):
        return False
    # 纯小写 hex（32 位以上）是密钥/哈希的常见形态，不能按"小写标识符"放行。
    if re.fullmatch(r"[0-9a-f]{32,}", value):
        return True
    # 纯小写字母数字的长随机串（>=24 且熵够）同样按凭证处理；短标识符
    # （default_sales / seed-dingtalk-001）不满足长度或熵阈值。
    if re.fullmatch(r"[a-z0-9]{24,}", value) and shannon(value) >= 3.5:
        return True
    if re.fullmatch(r"[a-z0-9_]+", value):
        # 纯小写标识符（default_sales / seed-dingtalk-001 / hivemtk-platform-cs）
        return False
    if re.match(r"(?i)^(?:ak_|sk-|pk_|ghp_|xox|AKIA|AIza|eyJ)", value):
        return True
    has_digit = bool(re.search(r"\d", value))
    has_alpha = bool(re.search(r"[A-Za-z]", value))
    if not (has_digit and has_alpha):
        return False
    return shannon(value) >= 3.2


def value_after(line: str, start: int) -> str | None:
    """从字段名结束处取"右侧值"：支持 `key=value`、`key: value`、`key value`。"""
    rest = line[start:].lstrip(" \t")
    rest = re.sub(r"^(?:=>|:=|=|:)\s*", "", rest)
    if not rest:
        return None
    if rest[0] in {"'", '"'}:
        quote = rest[0]
        end = rest.find(quote, 1)
        if end < 0:
            return None
        return rest[1:end]
    if rest[0] in {":", "$", "<", "{", "("}:
        # psql 变量（:'x' / :x）、位置参数、占位符、列清单等
        return None
    match = VALUE_RE.match(rest)
    return match.group(0) if match else None


def scan_line(line: str) -> list[tuple[str, int]]:
    """返回该行的 [(规则名, 值长)]；不返回任何值本体。"""
    findings: list[tuple[str, int]] = []

    for name, pattern in KNOWN_PATTERNS:
        match = pattern.search(line)
        if match:
            findings.append((name, len(match.group(0))))

    for match in SENSITIVE_KEY.finditer(line):
        value = value_after(line, match.end())
        if value and looks_like_secret(value):
            findings.append(("SENSITIVE_FIELD", len(value)))
            break  # 同一行只报一次，行号已足以定位

    for match in QUOTED_RE.finditer(line):
        value = match.group(1)
        if not CRED_CHARS_RE.fullmatch(value):
            continue
        if SAFE_LITERAL_PREFIX.match(value):
            continue
        if is_placeholder(value):
            continue
        # 纯小写 hex 密钥（32 位以上）没有大写字母，按普通"小写标识符"会漏。
        if re.fullmatch(r"[0-9a-f]{32,128}", value) and shannon(value) >= 3.5:
            findings.append(("HIGH_ENTROPY_LITERAL", len(value)))
            break
        if re.fullmatch(r"[a-z0-9]{24,128}", value) and shannon(value) >= 3.5:
            findings.append(("HIGH_ENTROPY_LITERAL", len(value)))
            break
        if not (re.search(r"[a-z]", value) and re.search(r"[A-Z]", value)
                and re.search(r"\d", value)):
            continue
        if shannon(value) >= 3.7:
            findings.append(("HIGH_ENTROPY_LITERAL", len(value)))
            break

    for match in BARE_TOKEN_RE.finditer(line):
        value = match.group(1)
        if SAFE_LITERAL_PREFIX.match(value):
            continue
        if is_placeholder(value):
            continue
        if re.fullmatch(r"[0-9a-f]{32,64}", value) and shannon(value) >= 3.5:
            findings.append(("HIGH_ENTROPY_TOKEN", len(value)))
            break
        if re.fullmatch(r"[a-z0-9]{24,64}", value) and shannon(value) >= 3.5:
            findings.append(("HIGH_ENTROPY_TOKEN", len(value)))
            break
        if not (re.search(r"[a-z]", value) and re.search(r"[A-Z]", value)
                and re.search(r"\d", value)):
            continue
        # 4.3 是实测阈值：CamelCase 的 Go 标识符约 4.0（不命中），随机 32 位
        # 字母数字约 4.7–4.9（命中）。低于它只保留字段名上下文判据。
        if shannon(value) >= 4.3:
            findings.append(("HIGH_ENTROPY_TOKEN", len(value)))
            break

    return findings


def scan_text(text: str) -> list[tuple[int, str, int]]:
    """返回 [(行号, 规则名, 值长)]。"""
    hits: list[tuple[int, str, int]] = []
    for lineno, line in enumerate(text.splitlines(), 1):
        for rule, length in scan_line(line):
            hits.append((lineno, rule, length))
    return hits


def collect_sql(paths: list[str], repo: Path) -> tuple[list[Path], list[str]]:
    """返回 (SQL 文件列表, 读取失败的路径)。"""
    explicit = bool(paths)
    resolved: list[Path] = []
    if explicit:
        for raw in paths:
            p = Path(raw)
            if p.is_dir():
                resolved.extend(sorted(p.rglob("*.sql")))
            elif p.is_file():
                if p.suffix.lower() != ".sql":
                    print(f"rc=2 不是 .sql 文件：{p}", file=sys.stderr)
                    raise SystemExit(2)
                resolved.append(p)
            else:
                print(f"rc=2 路径不存在：{p}", file=sys.stderr)
                raise SystemExit(2)
        return resolved, []

    proc = subprocess.run(
        ["git", "-C", str(repo), "ls-files", "--cached", "--others",
         "--exclude-standard", "-z"],
        capture_output=True)
    if proc.returncode != 0:
        print(f"rc=2 git ls-files 失败（rc={proc.returncode}）："
              f"{proc.stderr.decode('utf-8', 'replace').strip()}", file=sys.stderr)
        raise SystemExit(2)
    unreadable: list[str] = []
    for chunk in proc.stdout.split(b"\0"):
        if not chunk:
            continue
        rel = chunk.decode("utf-8", "surrogateescape")
        if rel.lower().endswith(".sql"):
            resolved.append(repo / rel)
    return resolved, unreadable


def run_self_check() -> int:
    """内存夹具：证明各条判据各自能开火，且干净 SQL 不误伤。"""
    # 合成假值：不对应任何系统，也不含 change_me/example/test 等占位词，
    # 否则"门没牙"与"夹具不满足前置"两种红会分不开。
    fake = "Zx9Qw3Er7Ty1Ui5Op2As4Df6Gh8Jk0Lm"
    fixtures: list[tuple[str, str, bool]] = [
        ("注释里的 merchant_key 赋值",
         f"-- 目标租户：tenant_id=1（商户 Example / merchant_key={fake}）\n", True),
        ("注释里的 appKey 空格分隔",
         f"-- 浮标 appKey ak_{fake}\n", True),
        ("敏感字段 + 引号字面量",
         f"INSERT INTO t (merchant_key) VALUES ('{fake}');\n", True),
        ("裸高熵 token（无字段名）",
         f"-- 生产密钥：{fake}\n", True),
        ("小写 hex 密钥（无大写也不能漏）",
         "-- 生产密钥：" + "0123456789abcdef" * 4 + "\n", True),
        ("纯小写字母数字密钥（>=24 位）",
         "-- 生产密钥：q7m2x9k4v1b8n5c3z6l0p8r2t4w6y1u3\n", True),
        ("长 msgid 示例不误伤",
         "-- 例：w_RX2-eFmY611r0RM6AvWb_CgYsfrkbRIfwFKs3_o98rUhgLKVfja9"
         "Gr09B2l6FTJR6VdhofyGGp-izhefE-fAd7BCqegtxhaMchyVgKhbW7R8lh8iSOCK2bxwSyfjcb\n",
         False),
        ("CamelCase Go 标识符不误伤",
         "-- 与 `BridgeChannelUnifyV2Migration` 完全等价\n", False),
        ("PEM 私钥块",
         "-----BEGIN OPENSSH PRIVATE KEY-----\n", True),
        ("AWS access key 形状", "AKIA" + "IOSFODNN7EXAMPLE\n", True),
        ("DDL 列定义不误伤",
         "CREATE TABLE t (merchant_key VARCHAR(64), secret TEXT, token TEXT);\n", False),
        ("psql 变量注入不误伤",
         "UPDATE t SET merchant_key = :'merchant_key', app_key = :'app_key';\n", False),
        ("占位符不误伤",
         "-- merchant_key=<merchant-key>，appKey=YOUR_APP_KEY\n", False),
        ("低熵文本不误伤",
         "-- 商户标识由部署方在平台侧配置，本脚本不记录\n", False),
    ]
    bad = 0
    for name, text, expect_hit in fixtures:
        hits = scan_text(text)
        if bool(hits) != expect_hit:
            got = "命中" if hits else "未命中"
            print(f"  SELF-CHECK 失败：{name} 实际{got}（期望"
                  f"{'命中' if expect_hit else '不命中'}）")
            bad += 1
    if bad:
        return 1
    print(f"OK 自检：{len(fixtures)} 个夹具，各条判据各自能开火、干净 SQL 不误伤")
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(
        description="SQL 明文凭证静态闸（T-P0-0023 / F-S169-01）")
    parser.add_argument("paths", nargs="*",
                        help="要扫的 .sql 文件或目录（缺省 = git 列出的全仓 *.sql）")
    parser.add_argument("--repo", default=str(REPO_ROOT),
                        help="仓根（缺省 = 本脚本所在仓库）")
    parser.add_argument("--self-check", action="store_true",
                        help="只跑内存夹具，证明判据有牙")
    args = parser.parse_args()

    if args.self_check:
        return run_self_check()

    repo = Path(args.repo).resolve()
    files, unreadable = collect_sql(args.paths, repo)
    if not files:
        print(f"rc=2 扫描面为 0：{repo} 下没有任何 .sql 文件 —— "
              "零命中可能只是没扫到，本门的读数不可信", file=sys.stderr)
        return 2

    failed = 0
    scanned = 0
    for path in files:
        try:
            text = path.read_text(encoding="utf-8")
        except (OSError, UnicodeDecodeError) as exc:
            unreadable.append(f"{path} ({type(exc).__name__})")
            continue
        scanned += 1
        try:
            shown = path.resolve().relative_to(repo)
        except ValueError:
            shown = path
        for lineno, rule, length in scan_text(text):
            failed = 1
            print(f"  FAIL {shown}:{lineno} [{rule}] 命中（值长 {length}，本体不打印）")

    print(f"扫描面: {len(files)} 个 .sql / 实际读取 {scanned} 个"
          + (f" / 读不到 {len(unreadable)} 个" if unreadable else ""))
    for item in unreadable:
        print(f"  UNREADABLE: {item} —— 这个文件没扫到，读数不是全量")

    if failed:
        print("FAIL：SQL 明文凭证检查未通过。\n"
              "   凭证必须由运行时注入（psql -v / \\getenv / 环境变量），不得写入 SQL。\n"
              "   上面只给「文件:行号 + 规则 + 值长」：命中本体刻意不打印。")
        return 1
    print("OK：SQL 明文凭证检查通过：没有已知凭证格式、敏感字段字面量或高熵密钥串")
    return 0


if __name__ == "__main__":
    sys.exit(main())
