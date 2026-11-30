#!/usr/bin/env python3
"""FAQ 种子租户作用域静态闸 —— 两个手工 FAQ 脚本不许再写死 tenant 1 / agent 1。

覆盖范围（T-P1-0350 / S169 F-S169-15）：
  - `scripts/fix_website_faq_seed.sql`
  - `scripts/import_website_faq.sql`

为什么需要它：

`fix_website_faq_seed.sql` 原本把 `tenant_id = 1 AND agent_id = 1` 写进 10 条 UPDATE；
INSERT 列清单没有 `tenant_id`（依赖列默认值 1），4 条 VALUES 行硬编码 `agent_id = 1`；
幂等 NOT EXISTS 与末尾自检 SELECT 同样写死 1。

`import_website_faq.sql` 虽然已把 VALUES/WHERE 改成 psql 变量，但守卫是
`\\warn + \\quit 2`；psql 的 `\\quit N` 不会设置退出码，缺变量时 rc 仍是 0。

两个脚本都不在任何自动迁移路径上，CI 也没有 SQL 执行面，所以这类缺陷可以躺很久
没人发现。本闸把「租户/智能体作用域必须来自 psql 变量，缺失时必须 rc≠0」变成
可重复执行的机械判据。

判据（对两个文件各自适用；任一命中即 rc=1）：

  1. 注释外的 SQL 不得出现 `tenant_id = 1` / `agent_id = 1`（含 `'1'` 写法），
     也不得出现旧 VALUES 行形状 `TRUE, 1, NOW()`（agent_id 字面量 1）。
  2. 必须有 `\\if :{?tid}` 与 `\\if :{?aid}` 两个守卫，且各自 else 分支同时含
     `\\warn` 与 `RAISE EXCEPTION`；`\\set ON_ERROR_STOP on` 必须在第一个守卫之前。
     —— psql 的 `\\quit N` **不会**设置退出码（`N` 只触发 "extra argument ignored"
     告警后被丢弃，见 PostgreSQL 15 `src/bin/psql/command.c` 的 `exec_command_quit`
     与 `HandleSlashCmds`），缺变量时 rc 仍是 0；只有制造 SQL 错误才能拿到 rc=3。
  3. 守卫与 `BEGIN;` 的顺序：BEGIN 必须晚于两个守卫（缺变量时不得进入写事务）。
  4. 每条 `UPDATE faq_entries` 的 WHERE 必须同时绑定
     `tenant_id = :'tid'::bigint` 与 `agent_id = :'aid'::bigint`。
  5. `INSERT INTO faq_entries` 的列清单必须含 `tenant_id` 与 `agent_id`，VALUES 必须
     使用 `:'tid'::bigint` / `:'aid'::bigint`，NOT EXISTS 必须按
     `f.tenant_id = v.tenant_id AND f.agent_id = v.agent_id` 判重。
  6. 末尾自检 SELECT（FROM faq_entries）必须按同一对变量过滤。

rc 口径（与 scripts/check-sql-secrets.py 一致）：
  0 = 零命中；1 = 有违规；2 = 门没跑起来（目标文件缺失/读失败/自检夹具失灵）。
  2 与 1 必须分开：2 是「这一维没判定」，不能读成绿。

执行：
  - `python3 scripts/check-faq-seed-tenant-scope.py`（默认检查上述两个文件）
  - 换文件：`python3 scripts/check-faq-seed-tenant-scope.py --file <path> --file <path>`
  - 牙齿：`python3 scripts/check-faq-seed-tenant-scope.py --self-check`
    （合成夹具 + 对两个真实文件做内存变异，证明两文件都能判绿/判红；
    不在工作树里造文件）
"""

from __future__ import annotations

import argparse
import re
import sys
from pathlib import Path

# Windows 控制台默认 cp936：统一按 UTF-8 输出，避免同一份脚本在 Git Bash/CI 里乱码。
for _stream in (sys.stdout, sys.stderr):
    try:
        _stream.reconfigure(encoding="utf-8", errors="replace")  # type: ignore[attr-defined]
    except (AttributeError, ValueError):
        pass

REPO = Path(__file__).resolve().parent.parent
DEFAULT_TARGETS = (
    REPO / "scripts" / "fix_website_faq_seed.sql",
    REPO / "scripts" / "import_website_faq.sql",
)

# 旧脚本的写死形状（注释剥掉后再匹配，避免把说明文字当成违规）。
HARDCODED = (
    ("tenant_id = 1", re.compile(r"\btenant_id\s*=\s*1\b", re.I)),
    ("tenant_id = '1'", re.compile(r"\btenant_id\s*=\s*'1'", re.I)),
    ("agent_id = 1", re.compile(r"\bagent_id\s*=\s*1\b", re.I)),
    ("agent_id = '1'", re.compile(r"\bagent_id\s*=\s*'1'", re.I)),
    ("VALUES 行 agent_id 字面量 1", re.compile(r"\bTRUE\s*,\s*1\s*,\s*NOW\s*\(\s*\)", re.I)),
)

GUARD = {var: re.compile(r"^\\if\s+:\{\?" + var + r"\}\s*$", re.M)
         for var in ("tid", "aid")}
ENDIF = re.compile(r"^\\endif\s*$", re.M)
ON_ERROR_STOP = re.compile(r"\\set\s+ON_ERROR_STOP\s+(?:on|true|1)\b", re.I)
BEGIN_STMT = re.compile(r"^\s*BEGIN\s*;", re.I | re.M)


def strip_comments(text: str) -> str:
    """去掉 `--` 行注释，但保留单引号字符串里的内容（SQL 字符串里可能出现 `--`）。"""
    out: list[str] = []
    for line in text.splitlines():
        in_string = False
        cut = len(line)
        i = 0
        while i < len(line):
            ch = line[i]
            if in_string:
                if ch == "'":
                    if i + 1 < len(line) and line[i + 1] == "'":  # '' 转义
                        i += 2
                        continue
                    in_string = False
            else:
                if ch == "'":
                    in_string = True
                elif ch == "-" and i + 1 < len(line) and line[i + 1] == "-":
                    cut = i
                    break
            i += 1
        out.append(line[:cut])
    return "\n".join(out)


def _line_of(code: str, pos: int) -> int:
    return code.count("\n", 0, pos) + 1


def split_statements(code: str) -> list[tuple[int, str]]:
    """按顶层 `;` 切语句，跳过单引号/双引号/$$ dollar-quote 内部的分号。

    FAQ 文案里可能出现 ASCII `;`；直接 `code.split(";")` 会把一条 INSERT 切碎，
    造成误报。这里只需要区分“字符串内”与“字符串外”，不做完整 SQL 词法解析。
    """
    statements: list[tuple[int, str]] = []
    start = 0
    i = 0
    n = len(code)
    in_single = in_double = False
    dollar_tag: str | None = None

    while i < n:
        ch = code[i]
        if dollar_tag is not None:
            if code.startswith(dollar_tag, i):
                i += len(dollar_tag)
                dollar_tag = None
                continue
            i += 1
            continue
        if in_single:
            if ch == "'":
                if i + 1 < n and code[i + 1] == "'":  # '' 转义
                    i += 2
                    continue
                in_single = False
            i += 1
            continue
        if in_double:
            if ch == '"':
                if i + 1 < n and code[i + 1] == '"':
                    i += 2
                    continue
                in_double = False
            i += 1
            continue
        if ch == "'":
            in_single = True
            i += 1
            continue
        if ch == '"':
            in_double = True
            i += 1
            continue
        if ch == "$":
            tag = re.match(r"\$[A-Za-z_][A-Za-z0-9_]*\$|\$\$", code[i:])
            if tag:
                dollar_tag = tag.group(0)
                i += len(dollar_tag)
                continue
        if ch == ";":
            statements.append((start, code[start:i]))
            start = i + 1
        i += 1

    statements.append((start, code[start:]))
    return [(offset, stmt) for offset, stmt in statements if stmt.strip()]


def inspect(text: str) -> list[str]:
    """返回违规列表；空列表 = 通过。纯函数，供 --self-check 复用。"""
    problems: list[str] = []
    code = strip_comments(text)

    # 1) 不许再有写死的租户/智能体。
    for label, pattern in HARDCODED:
        for match in pattern.finditer(code):
            problems.append(
                "line %d 仍出现写死作用域（%s）：应改为 :'tid'::bigint / :'aid'::bigint"
                % (_line_of(code, match.start()), label)
            )

    # 2) 守卫 + 真非零退出机制。
    on_error = ON_ERROR_STOP.search(code)
    if on_error is None:
        problems.append(
            "缺 `\\set ON_ERROR_STOP on`：RAISE EXCEPTION 之后 psql 不会中止，失败会被吞掉"
        )

    first_guard_pos: int | None = None
    for var, guard_re in GUARD.items():
        guard = guard_re.search(code)
        if guard is None:
            problems.append(
                "缺 `\\if :{?%s}` 守卫：变量缺失时无法 fail-closed（不允许有默认值）" % var
            )
            continue
        if first_guard_pos is None or guard.start() < first_guard_pos:
            first_guard_pos = guard.start()

        end = ENDIF.search(code, guard.end())
        block = code[guard.end(): end.start()] if end else code[guard.end():]
        if end is None:
            problems.append("`%s` 守卫缺 `\\endif`" % var)
        if not re.search(r"\\warn\b", block):
            problems.append("`%s` 守卫的 else 分支缺 `\\warn`（错误原因要写 stderr）" % var)
        if not re.search(r"\bRAISE\s+EXCEPTION\b", block, re.I):
            problems.append(
                "`%s` 守卫没有 RAISE EXCEPTION：psql 的 `\\quit N` 不设置退出码"
                "（N 被忽略），缺变量仍 rc=0；必须制造 SQL 错误才能 rc=3" % var
            )
        if re.search(r"^\s*\\quit\b", block, re.M):
            problems.append(
                "`%s` 守卫用了 `\\quit`：它总是 rc=0，不能作为 fail-closed 的退出手段" % var
            )

    if on_error is not None and first_guard_pos is not None and on_error.start() > first_guard_pos:
        problems.append("`\\set ON_ERROR_STOP on` 必须出现在第一个租户守卫之前")

    # 3) 守卫必须先于写事务。
    begin = BEGIN_STMT.search(code)
    if begin is None:
        problems.append("缺 `BEGIN;`：脚本的写操作必须在事务里")
    elif first_guard_pos is not None and begin.start() < first_guard_pos:
        problems.append("`BEGIN;` 出现在租户守卫之前：缺变量时已经进入写事务，不是 fail-closed")

    # 4-6) 逐条语句检查租户绑定。
    update_re = re.compile(r"\bUPDATE\s+faq_entries\b", re.I)
    insert_re = re.compile(r"\bINSERT\s+INTO\s+faq_entries\b", re.I)
    delete_re = re.compile(r"\bDELETE\s+FROM\s+faq_entries\b", re.I)
    select_from_faq_re = re.compile(r"\bSELECT\b[\s\S]*\bFROM\s+faq_entries\b", re.I)
    tenant_bind = re.compile(r"\btenant_id\s*=\s*:'tid'::bigint\b")
    agent_bind = re.compile(r"\bagent_id\s*=\s*:'aid'::bigint\b")

    updates = inserts = selects = 0
    for offset, statement in split_statements(code):
        stmt = statement.strip()
        line = _line_of(code, offset + len(statement) - len(statement.lstrip()))
        if update_re.search(stmt):
            updates += 1
            if not tenant_bind.search(stmt):
                problems.append(
                    "line %d 的 UPDATE faq_entries 缺 `tenant_id = :'tid'::bigint`" % line
                )
            if not agent_bind.search(stmt):
                problems.append(
                    "line %d 的 UPDATE faq_entries 缺 `agent_id = :'aid'::bigint`" % line
                )
        elif insert_re.search(stmt):
            inserts += 1
            header = re.search(
                r"\bINSERT\s+INTO\s+faq_entries\s*\((.*?)\)\s*SELECT", stmt, re.I | re.S
            )
            if header is None:
                problems.append("line %d 的 INSERT INTO faq_entries 列清单无法解析" % line)
            else:
                cols = [c.strip().lower() for c in header.group(1).split(",") if c.strip()]
                if "tenant_id" not in cols:
                    problems.append(
                        "line %d 的 INSERT 列清单缺 tenant_id：省略列会吃列默认值 1，写进错误租户"
                        % line
                    )
                if "agent_id" not in cols:
                    problems.append("line %d 的 INSERT 列清单缺 agent_id：智能体作用域无法显式绑定" % line)
            if not re.search(r":'tid'::bigint", stmt):
                problems.append("line %d 的 INSERT VALUES 没有使用 `:'tid'::bigint`" % line)
            if not re.search(r":'aid'::bigint", stmt):
                problems.append("line %d 的 INSERT VALUES 没有使用 `:'aid'::bigint`" % line)
            if not re.search(r"\bf\.tenant_id\s*=\s*v\.tenant_id\b", stmt, re.I):
                problems.append(
                    "line %d 的 INSERT NOT EXISTS 判重没有绑定 `f.tenant_id = v.tenant_id`" % line
                )
            if not re.search(r"\bf\.agent_id\s*=\s*v\.agent_id\b", stmt, re.I):
                problems.append(
                    "line %d 的 INSERT NOT EXISTS 判重没有绑定 `f.agent_id = v.agent_id`" % line
                )
        elif delete_re.search(stmt):
            if not tenant_bind.search(stmt):
                problems.append("line %d 的 DELETE faq_entries 缺 `tenant_id = :'tid'::bigint`" % line)
            if not agent_bind.search(stmt):
                problems.append("line %d 的 DELETE faq_entries 缺 `agent_id = :'aid'::bigint`" % line)
        elif select_from_faq_re.search(stmt):
            selects += 1
            if not tenant_bind.search(stmt):
                problems.append(
                    "line %d 的自检 SELECT 缺 `tenant_id = :'tid'::bigint` 过滤，会把别的租户的数据打出来"
                    % line
                )
            if not agent_bind.search(stmt):
                problems.append("line %d 的自检 SELECT 缺 `agent_id = :'aid'::bigint` 过滤" % line)

    if updates == 0:
        problems.append("没有发现 UPDATE faq_entries：脚本被清空或改写成了别的形状？")
    if inserts == 0:
        problems.append("没有发现 INSERT INTO faq_entries：脚本被清空或改写成了别的形状？")
    if selects == 0:
        problems.append("没有发现末尾自检 SELECT（FROM faq_entries）：验收证据缺失")

    return problems


# ── 牙齿夹具（只驻内存） ────────────────────────────────────────────────────
CLEAN_SAMPLE = r"""
\set ON_ERROR_STOP on

\if :{?tid}
\else
  \warn 'missing tid'
  DO $$ BEGIN RAISE EXCEPTION 'missing tid'; END $$;
\endif

\if :{?aid}
\else
  \warn 'missing aid'
  DO $$ BEGIN RAISE EXCEPTION 'missing aid'; END $$;
\endif

SELECT :'tid'::bigint AS tid, :'aid'::bigint AS aid;

BEGIN;

UPDATE faq_entries SET keywords = ARRAY['k']
WHERE tenant_id = :'tid'::bigint AND agent_id = :'aid'::bigint AND question = 'q';

INSERT INTO faq_entries
    (tenant_id, question, answer, keywords, category, intent, confidence, enabled, agent_id, created_at, updated_at)
SELECT * FROM (VALUES
    (:'tid'::bigint, 'q', 'a', ARRAY['k'], 'c', 'i', 0.9, TRUE, :'aid'::bigint, NOW(), NOW())
) AS v(tenant_id, question, answer, keywords, category, intent, confidence, enabled, agent_id, created_at, updated_at)
WHERE NOT EXISTS (
    SELECT 1 FROM faq_entries f
    WHERE f.tenant_id = v.tenant_id AND f.agent_id = v.agent_id AND f.question = v.question
);

COMMIT;

SELECT id, tenant_id, agent_id FROM faq_entries
WHERE tenant_id = :'tid'::bigint AND agent_id = :'aid'::bigint ORDER BY id;
"""

BAD_SAMPLES: tuple[tuple[str, str], ...] = (
    (
        "写死 tenant_id = 1",
        CLEAN_SAMPLE.replace(
            "WHERE tenant_id = :'tid'::bigint AND agent_id = :'aid'::bigint AND question = 'q'",
            "WHERE tenant_id = 1 AND agent_id = :'aid'::bigint AND question = 'q'",
        ),
    ),
    (
        "缺 tid 守卫",
        re.sub(r"\\if :\{\?tid\}.*?\\endif", "", CLEAN_SAMPLE, flags=re.S),
    ),
    (
        "守卫用 \\quit 2 冒充非零退出",
        CLEAN_SAMPLE.replace(
            "DO $$ BEGIN RAISE EXCEPTION 'missing tid'; END $$;", "\\quit 2"
        ),
    ),
    (
        "ON_ERROR_STOP 缺失",
        CLEAN_SAMPLE.replace("\\set ON_ERROR_STOP on", ""),
    ),
    (
        "INSERT 列清单缺 tenant_id",
        CLEAN_SAMPLE.replace("(tenant_id, question,", "(question,"),
    ),
    (
        "BEGIN 早于守卫",
        "BEGIN;\n" + CLEAN_SAMPLE,
    ),
    (
        "DELETE 缺租户过滤",
        CLEAN_SAMPLE + "\nDELETE FROM faq_entries;\n",
    ),
)


def self_check() -> int:
    failures: list[str] = []

    clean_problems = inspect(CLEAN_SAMPLE)
    if clean_problems:
        failures.append("干净样本被误伤：\n  " + "\n  ".join(clean_problems))

    # 文案里带 ASCII 分号时，语句切分不能把 INSERT 切碎（防止闸自己误报）。
    semicolon_sample = CLEAN_SAMPLE.replace("'q', 'a',", "'q', 'a; b',")
    if semicolon_sample == CLEAN_SAMPLE:
        failures.append("牙齿夹具失效：分号样本替换目标不存在")
    else:
        semicolon_problems = inspect(semicolon_sample)
        if semicolon_problems:
            failures.append(
                "字符串内分号导致误报：\n  " + "\n  ".join(semicolon_problems)
            )

    for label, sample in BAD_SAMPLES:
        problems = inspect(sample)
        if not problems:
            failures.append("牙口失效：%s 未命中任何判据" % label)

    # 两个真实文件都必须判绿；各自做内存变异后必须判红。
    # 这样 self-check 直接证明「两个文件」都在判据覆盖内，而不是只验一份合成样本。
    mutation_count = 0
    for target in DEFAULT_TARGETS:
        if not target.is_file():
            failures.append("真实文件缺失：%s" % target)
            continue
        try:
            text = target.read_text(encoding="utf-8", errors="replace")
        except OSError as exc:
            failures.append("真实文件读取失败：%s（%s）" % (target, exc))
            continue

        problems = inspect(text)
        if problems:
            failures.append(
                "%s 当前应判绿却判红：\n  %s" % (target.name, "\n  ".join(problems))
            )
            continue

        mutations = (
            (
                "写死 tenant_id = 1",
                text.replace("tenant_id = :'tid'::bigint", "tenant_id = 1", 1),
            ),
            (
                "去掉 ON_ERROR_STOP",
                text.replace("\\set ON_ERROR_STOP on", "", 1),
            ),
            (
                "守卫用 \\quit 2 冒充非零退出",
                re.sub(
                    r"DO \$\$ BEGIN RAISE EXCEPTION '[^']*'; END \$\$;",
                    lambda _match: "\\quit 2",
                    text,
                    count=1,
                ),
            ),
            (
                "删除 aid 守卫",
                re.sub(r"\\if :\{\?aid\}.*?\\endif", "", text, flags=re.S),
            ),
            (
                "INSERT 列清单缺 tenant_id",
                text.replace("(tenant_id, question,", "(question,", 1),
            ),
        )
        for label, mutated in mutations:
            if mutated == text:
                failures.append("%s 变异夹具失效：%s 没有改动文本" % (target.name, label))
            elif not inspect(mutated):
                failures.append("%s 变异后未判红：%s" % (target.name, label))
            else:
                mutation_count += 1

    if failures:
        print("── FAQ 种子租户作用域闸自检（FAILED）──", file=sys.stderr)
        for failure in failures:
            print("  " + failure, file=sys.stderr)
        return 2

    print(
        "OK self-check：干净样本 0 命中；%d 个坏样本全部判红；"
        "2 个真实文件判绿，且 %d 个内存变异全部判红"
        % (len(BAD_SAMPLES), mutation_count)
    )
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(description="FAQ 种子租户作用域静态闸")
    parser.add_argument(
        "--file",
        action="append",
        default=None,
        help="待检查的 SQL 文件，可重复；默认检查 fix/import 两个 FAQ 种子脚本",
    )
    parser.add_argument("--self-check", action="store_true", help="跑合成夹具与真实文件变异")
    args = parser.parse_args()

    if args.self_check:
        return self_check()

    targets = [Path(p) for p in args.file] if args.file else list(DEFAULT_TARGETS)
    if not targets:
        print("✗ 没有待检查文件（rc=2：区分「没扫」与「零命中」）", file=sys.stderr)
        return 2

    all_problems: list[tuple[Path, list[str]]] = []
    for target in targets:
        if not target.is_file():
            print(
                "✗ 目标文件不存在：%s（rc=2：区分「没扫」与「零命中」）" % target,
                file=sys.stderr,
            )
            return 2
        try:
            text = target.read_text(encoding="utf-8")
        except OSError as exc:
            print("✗ 目标文件读取失败：%s（%s）" % (target, exc), file=sys.stderr)
            return 2
        problems = inspect(text)
        if problems:
            all_problems.append((target, problems))

    if all_problems:
        print("── FAQ 种子租户作用域闸（FAILED）──")
        for target, problems in all_problems:
            for problem in problems:
                print("  %s: %s" % (target.name, problem))
        print()
        print("判据见脚本头注释；修复方向：tid/aid 全程走 psql 变量，缺失时 rc≠0 且不写库。")
        return 1

    for target in targets:
        print(
            "OK faq-seed-tenant-scope：%s 的 UPDATE / INSERT / NOT EXISTS / 自检全部绑定 "
            ":'tid' / :'aid'，且无写死 1" % target.name
        )
    return 0


if __name__ == "__main__":
    sys.exit(main())
