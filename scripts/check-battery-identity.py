#!/usr/bin/env python3
from __future__ import annotations

import argparse
import ast
import builtins
import io
import re
import sys
import tempfile
from pathlib import Path
from tokenize import COMMENT, generate_tokens

ROOT = Path(__file__).resolve().parents[1]
LOGROOT = "docs/superpowers/specs/ledger/logs/"
PHRASE = "基线字节"
EXCLUDE = {"mut_dispose.py"}

EMIT = re.compile(r"\bidentity\(|" + PHRASE)

CLAIM_HEAD_ONLY = "不进本轮读数"
CLONE_DST = re.compile(r"=\s*clone\s*/")
QUANTIFY = ("overlay=", "已在 HEAD", "覆盖 {")

NOT_A_BATTERY = {
    "R23retention": "R23 保留策略一次性核查读数，人工重定向，无驱动可挂",
    "R23dedup": "R23 入站去重首轮九格的逐格日志（`CONTROL.log`／`K1…K9-*.log`），由人工命令行"
                "重定向落盘；`mut_ingest_dedup_r23.py` 的代码里没有仓库内落点（只在 docstring 里"
                "引用这一族），故它不进成员名单——这条登记同时是本门的一处口径盲区：argv 指进树内"
                "的一次性读数不会有驱动归属",
    "MenuRouteAudit": "`menu-route-role-audit.py` 经 `make audit-rbac-surface` 生成的菜单、路由守卫与"
                      "前端调用图对账报告，不执行变异注码，不是常驻变异电池；默认落点在本族，"
                      "每轮 `00-provenance.log` 自带 HEAD、事实源摘要和复现命令",
}
DEFERRED = {
    "mut_send_verify_b24.py": (
        "B24sendverify",
        "无身份发射点；树里 `run2-16cells` 18 份产物按短语命中 0 份 ⇒ 读数测于哪一笔字节无从查起"),
    "mut_dedupkey_shape_r22.py": (
        "R22dedupkey",
        "无身份发射点；族目录只有 4 份无戳的一次性产物 ⇒ 合入门禁前需该泳道自补 `battlog.identity`"),
    "mut_review_r22_teeth.py": (
        "R22-teeth",
        "无身份发射点（旧规则把它 docstring 里引用的 `logs/R25` 当成族，判错了对象）；"
        "该族 10 份产物按短语命中 0 份"),
    "mut_sse_ack_r23.py": (
        "R23sseack",
        "无身份发射点；`first-run` 7 份产物按短语命中 0 份"),
    "mut_sentcache_r22lane.py": (
        "R22-lanes",
        "无身份发射点；该族是**平铺落点**（驱动把逐格日志直接写进族目录、没有轮次子目录），"
        "31 份产物按短语命中 0 份"),
}
DEFERRED_MAX = 5
TS_ROUND = re.compile(r"^\d{8}-\d{6}$")

OFFTREE = {
    "mut_brain_action_b19h.py": "判读只印 stdout、代码内无树内落点（B19h 扩展动作批）",
    "mut_command_log_ok_b20b.py": "判读只印 stdout、代码内无树内落点（B20b 指令日志批）",
    "mut_cron_err_b19c.py": "判读只印 stdout、代码内无树内落点（B19c 定时任务错误批）",
    "mut_d7verdict_b20g.py": "判读只印 stdout、代码内无树内落点（B20g D7 判定批）",
    "mut_dependency_b19.py": "判读只印 stdout、代码内无树内落点（B19 依赖批）",
    "mut_dingtalk_msgid_r22lane.py": "判读只印 stdout、代码内无树内落点（R22 泳道钉钉 msgId 臂）",
    "mut_extension_auth_b19h.py": "判读只印 stdout、代码内无树内落点（B19h 扩展鉴权批）",
    "mut_host_gate_b19f.py": "判读只印 stdout、代码内无树内落点（B19f Host 闸门批）",
    "mut_prune_batch_b19g.py": "判读只印 stdout、代码内无树内落点（B19g 清理批）",
    "mut_push_budget_b20d.py": "判读只印 stdout、代码内无树内落点（B20d 推送预算批）",
    "mut_session_err_b19d.py": "判读只印 stdout、代码内无树内落点（B19d 会话错误批）",
    "mut_step_cap_b19e.py": "判读只印 stdout、代码内无树内落点（B19e 步长上限批）",
    "mut_submit_enter_b18.py": "判读只印 stdout、代码内无树内落点（B18 提交回车批）",
    "mut_write_claim_a12.py": "判读只印 stdout、代码内无树内落点（A12 写回声明批）",
    "mut_d7gate_r22lane.py": "代码内无落点；docstring 引用的 `logs/b-phase/lane-2-d7-gate-findings.md`"
                             " 是**别人族**里人工重定向的分析件，不是本驱动的产物",
    "mut_outbound_claim_r22lane.py": "代码内无落点；docstring 引用的 `logs/b-phase/lane-5-outbound-ack-findings.md`"
                                     " 同上（旧规则正是把它判成 `b-phase` 族、张冠李戴的那一枚）",
    "mut_ingest_dedup_r23.py": "代码内无落点；docstring 引用的 `logs/R23dedup/` 九格是首轮人工重定向的读数",
    "mut_retention_a6.py": "代码内无落点；树里那份 `logs/R22-lanes/mut_retention_a6-d23-cell-r22close.log`"
                           " 是 stdout 重定向的单份读数，非驱动自己写盘",
}
OFFTREE_MAX = 18


def offtree_accounting(candidates: list, admitted: set, registry: dict, cap: int) -> list:
    bad = []
    unlisted = sorted({p.name for p in candidates} - admitted - set(registry))
    for name in unlisted:
        bad.append(f"O1 `{name}` 在盘上、既没进门也没登记 ⇒ 静默排除（本门从头到尾没看过它）；"
                   "补 `battlog.identity`＋树内落点后自动进门，否则必须写进 `OFFTREE` 并说明为什么")
    if len(registry) > cap:
        bad.append(f"O2 树外落点登记 {len(registry)} 枚 > 上界 {cap} ⇒ 登记面只许减不许增")
    on_disk = {p.name for p in candidates}
    for name, reason in sorted(registry.items()):
        if name not in on_disk:
            bad.append(f"O3 条目 `{name}` 已不在 `scripts/mut_*.py` 里 ⇒ 登记过期，删条目")
            continue
        if name in admitted:
            bad.append(f"O4 条目 `{name}` 过期：该驱动现在已有代码内树内落点、已自动进门 ⇒ 删条目，"
                       "让 A1／A2／A4 直接判它")
            continue
        if not reason.strip():
            bad.append(f"O5 条目 `{name}` 理由为空 ⇒ 豁免不许留空条目")
    return bad


def debt_accounting(deferred: dict, fam_by_driver: dict, verdicts: dict, cap: int) -> list:
    bad = []
    if len(deferred) > cap:
        bad.append(f"D0 债务登记 {len(deferred)} 枚 > 上界 {cap} ⇒ 登记面只许减不许增，"
                   "新增一枚无身份行的常驻电池应当去补 `battlog.identity`，不是加条目")
    for name, (fam, reason) in sorted(deferred.items()):
        if name not in fam_by_driver:
            bad.append(f"D1 条目 `{name}` 已不在成员名单 ⇒ 登记过期（驱动改名或落点迁走），删条目")
            continue
        if not reason.strip():
            bad.append(f"D2 条目 `{name}` 理由为空 ⇒ 豁免不许留空条目")
        if fam not in fam_by_driver[name]:
            bad.append(f"D3 条目 `{name}` 登记的族 `{fam}` 与其代码内落点"
                       f"（{', '.join(sorted(fam_by_driver[name])) or '无'}）不符 ⇒ 指错了对象")
        if verdicts.get(fam, ("", ""))[0] == "有身份行":
            bad.append(f"D4 条目 `{name}` 过期：族 `{fam}` 最近一轮产物已实测到身份行 ⇒ 删条目，"
                       "让 A4 直接判它")
    return bad


def families_of(code) -> set:
    out = set()
    for _, ln in code:
        for m in re.finditer(re.escape(LOGROOT) + r"([A-Za-z0-9_-]+)", ln):
            out.add(m.group(1))
    return out



def tree_families() -> list:
    base = ROOT / LOGROOT
    if not base.is_dir():
        return []
    return sorted(p.name for p in base.iterdir() if p.is_dir())


def accounting(covered: set, registered: dict, on_disk: list) -> list:
    bad = []
    for fam in on_disk:
        if fam in covered:
            continue
        reason = registered.get(fam)
        if reason is None:
            bad.append(f"A5 族 `{fam}` 在树里有轮次目录，却既无驱动归属、也未登记为『非电池』"
                       "⇒ 本门的产物轴从来不看它")
        elif not reason.strip():
            bad.append(f"A5 族 `{fam}` 登记为非电池但理由为空 ⇒ 豁免不许留空条目")
    for fam in sorted(set(registered) - set(on_disk)):
        bad.append(f"A5 非电池名单里的 `{fam}` 在树里已没有轮次目录 ⇒ 豁免条目过期，要么删要么改成驱动族")
    for fam in sorted(set(registered) & covered):
        bad.append(f"A5 族 `{fam}` 既有驱动归属又登记为非电池 ⇒ 两种身份不能同时成立")
    return bad


def candidates() -> list[Path]:
    out = [p for p in sorted((ROOT / "scripts").glob("mut_*.py")) if p.name not in EXCLUDE]
    probe = ROOT / "scripts/cap-ab-53300-probe.py"
    if probe.exists():
        out.append(probe)
    return out


def drivers() -> list[Path]:
    return [p for p in candidates() if admits(p)]


def admits(p: Path) -> bool:
    text = p.read_text(encoding="utf-8")
    if LOGROOT not in text:
        return False
    code = code_lines(text)
    return code is None or bool(families_of(code))


def code_lines(text: str):
    lines = text.splitlines()
    blanked = [False] * (len(lines) + 2)
    try:
        tree = ast.parse(text)
    except SyntaxError:
        return None
    for node in ast.walk(tree):
        body = getattr(node, "body", None)
        if not isinstance(body, list) or not body:
            continue
        first = body[0]
        if (isinstance(first, ast.Expr) and isinstance(first.value, ast.Constant)
                and isinstance(first.value.value, str)):
            for i in range(first.lineno, min(first.end_lineno, len(lines)) + 1):
                blanked[i] = True
    try:
        for tok in generate_tokens(io.StringIO(text).readline):
            if tok.type == COMMENT:
                ln = tok.start[0]
                if 1 <= ln <= len(lines) and not blanked[ln]:
                    lines[ln - 1] = lines[ln - 1][: tok.start[1]]
    except Exception:
        return None
    return [(i, ln) for i, ln in enumerate(lines, 1) if not blanked[i]]


def gitignore_pairs() -> set:
    text = (ROOT / ".gitignore").read_text(encoding="utf-8")
    dirs, logs = set(), set()
    for line in text.splitlines():
        m = re.fullmatch(r"!docs/superpowers/specs/ledger/logs/([^/]+)/", line.strip())
        if m:
            dirs.add(m.group(1))
        m = re.fullmatch(r"!docs/superpowers/specs/ledger/logs/([^/]+)/\*\*/\*\.log", line.strip())
        if m:
            logs.add(m.group(1))
    return dirs & logs


def check(code, pairs: set, family, order_cleared: bool = False) -> list:
    bad = []
    fams = {family} if isinstance(family, str) else set(family)
    tee = [i for i, ln in code if "tee_to(" in ln]
    wr = [i for i, ln in code if ".write_text(" in ln]
    emit = [i for i, ln in code if EMIT.search(ln)]
    if not emit:
        bad.append(f"A2 代码行里没有身份发射点（`identity(` 或字面 `{PHRASE}`）："
                   "产物里查不到这轮读的是哪一笔字节")
    elif tee:
        if not any(e > min(tee) for e in emit):
            bad.append(f"A2 顺序失效：tee 之后没有任何身份发射行（首个 `tee_to(` 在第 {min(tee)} 行，"
                       f"发射行在 {emit}）⇒ 身份行早于产物打开，只进终端不进日志")
    elif wr:
        if not any(e < w for e in emit for w in wr):
            bad.append(f"A2 顺序失效：身份发射行 {emit} 不早于任何一次 `.write_text(` {wr}"
                       "⇒ 身份行没赶上那份产物")
    else:
        bad.append("A1 代码行里既不 `tee_to(` 也不 `.write_text(`：产物打开点找不到，身份行无处可落")
    for fam in (sorted(fams) if fams else [family]):
        if fam and fam not in pairs:
            bad.append(f"A3 族 `{fam}` 在 `.gitignore` 里没有成对例外行（目录行 + `**/*.log` 行）")
    text = "\n".join(ln for _, ln in code)
    overlaid = "shutil.copy2(" in text and CLONE_DST.search(text) is not None
    if overlaid and CLAIM_HEAD_ONLY in text:
        bad.append(f"A6a 装架把来树文件覆盖进克隆（`shutil.copy2(`）却声明『{CLAIM_HEAD_ONLY}』"
                   "⇒ 身份行与机制相反；改传 `identity(..., overlay=[...])` 让份数现测")
    if overlaid and not any(m in text for m in QUANTIFY):
        bad.append("A6b 覆盖来树字节进了克隆，全驱动却没有一个现测份数"
                   f"（`{'`／`'.join(QUANTIFY)}` 三者皆无）"
                   "⇒ 身份行说不出本轮究竟读了来树几份，读数无法复算")
    if order_cleared:
        bad = [b for b in bad if "顺序失效" not in b]
    return bad


BUILTIN_NAMES = set(dir(builtins))


def undefined_calls(text: str) -> list:
    try:
        tree = ast.parse(text)
    except SyntaxError as exc:
        return [f"A7 解析失败（ast.parse：{exc.msg} 第 {exc.lineno} 行）⇒ 名字轴读不到，向红偏置"]
    defined = set()
    for n in ast.walk(tree):
        if isinstance(n, (ast.FunctionDef, ast.AsyncFunctionDef, ast.ClassDef)):
            defined.add(n.name)
        elif isinstance(n, (ast.Import, ast.ImportFrom)):
            for a in n.names:
                defined.add((a.asname or a.name).split(".")[0])
        elif isinstance(n, ast.Name) and isinstance(n.ctx, ast.Store):
            defined.add(n.id)
        elif isinstance(n, ast.arg):
            defined.add(n.arg)
        elif isinstance(n, ast.ExceptHandler) and n.name:
            defined.add(n.name)
        elif isinstance(n, (ast.Global, ast.Nonlocal)):
            defined.update(n.names)
    bad = []
    for n in ast.walk(tree):
        if isinstance(n, ast.Call) and isinstance(n.func, ast.Name):
            f = n.func.id
            if f not in defined and f not in BUILTIN_NAMES:
                bad.append(f"A7 第 {n.lineno} 行调用本文件里未定义的名字 `{f}`"
                           "⇒ 编译绿、跑到那行才炸（合并带进来的悬空引用正是这一形）")
    return bad


def artifact_verdict(family: str):
    fam = ROOT / LOGROOT / family
    if not fam.is_dir():
        return "无轮次目录", f"{LOGROOT}{family}/ 不存在 ⇒ 本族的常驻产物从未落进仓库树"
    rounds = sorted((p for p in fam.iterdir() if p.is_dir()), key=lambda p: p.name)
    if not rounds:
        flat = [p for p in fam.iterdir() if p.is_file()]
        if flat:
            hit = [p.name for p in flat if PHRASE in p.read_text(encoding="utf-8", errors="replace")]
            if not hit:
                return "缺身份行", (f"平铺落点（无轮次目录）共 {len(flat)} 份产物，"
                                    f"按短语 `{PHRASE}` 命中 0 份 ⇒ 这轮读数测于哪一笔字节无从查起")
            return "有身份行", (f"平铺落点（无轮次目录）共 {len(flat)} 份产物，"
                                f"{len(hit)} 份带 `{PHRASE}`（{', '.join(sorted(hit)[:3])}"
                                f"{' 等' if len(hit) > 3 else ''}）")
        return "无轮次目录", f"{LOGROOT}{family}/ 下没有任何轮次目录"
    dated = [p for p in rounds if TS_ROUND.match(p.name)]
    last = dated[-1] if dated else rounds[-1]
    undated = len(rounds) - len(dated)
    files = [p for p in last.rglob("*") if p.is_file()]
    hit = [p.name for p in files if PHRASE in p.read_text(encoding="utf-8", errors="replace")]
    if not hit:
        return "缺身份行", (f"最近一轮 `{last.name}` 共 {len(files)} 份产物，"
                            f"按短语 `{PHRASE}` 命中 0 份 ⇒ 这轮读数测于哪一笔字节无从查起")
    return "有身份行", (f"最近一轮 `{last.name}` 共 {len(files)} 份产物，"
                        f"{len(hit)} 份带 `{PHRASE}`（{', '.join(sorted(hit)[:3])}"
                        f"{' 等' if len(hit) > 3 else ''}）"
                        + (f"｜另有 {undated} 个无时间戳轮次不参与『最近』判定" if undated else ""))


def selftest() -> int:
    cases = [
        ("T1 缺身份行 ⇒ A2 开火（不许因为 tee 在就放行）",
         "tee_to(LOGDIR / '00-run.log')\nprint('判定')\n", {"X"}, "X", "A2 代码行里没有身份发射点"),
        ("T2 身份行早于 tee ⇒ A2 顺序分支开火",
         "print(identity(ROOT))\ntee_to(LOGDIR / '00-run.log')\n", {"X"}, "X", "顺序失效"),
        ("T3 族只有目录行 ⇒ A3 开火（目录能建、文件不入库）",
         "tee_to(LOGDIR / '00-run.log')\nidentity(ROOT)\n", set(), "X", "A3 族"),
        ("T4 正控制：tee 在前、身份在后、族成对 ⇒ 合格",
         "tee_to(LOGDIR / '00-run.log')\nidentity(ROOT)\n", {"X"}, "X", ""),
        ("T5 只有 tee 没有身份行 ⇒ A2 开火（本族的原始失效形状）",
         "tee_to(LOGDIR / '00-run.log')\n", {"X"}, "X", "A2 代码行里没有身份发射点"),
        ("T6 write_text 型：身份行早于写盘 ⇒ 合格（探针件的正当形状）",
         "lines.append(identity(ROOT))\nsummary.write_text(x)\n", {"X"}, "X", ""),
        ("T7 write_text 型：身份行排在**所有**写盘之后 ⇒ 顺序分支开火",
         "a.write_text(x)\nb.write_text(y)\nlines.append(identity(ROOT))\n", {"X"}, "X", "顺序失效"),
        ("T8 既无 tee 也无 write_text ⇒ A1 开火（身份行无处可落）",
         "identity(ROOT)\n", {"X"}, "X", "A1 代码行里既不"),
        ("T9 tee 与 write_text 都有、身份在 tee 之前 ⇒ 顺序分支开火（混形不许放行）",
         "identity(ROOT)\ntee_to(LOGDIR / '00-run.log')\nsummary.write_text(x)\n", {"X"}, "X",
         "顺序失效"),
        ("T10 `identity(` 只出现在行尾注释里 ⇒ A2 开火（注释不是调用点）",
         "tee_to(LOGDIR / '00-run.log')\nprint(x)  # 这里补一行 identity(ROOT) 的说明\n",
         {"X"}, "X", "A2 代码行里没有身份发射点"),
        ("T11 `基线字节` 只在模块 docstring 里 ⇒ A2 开火（散文不是发射点）",
         '"""驱动说明：基线字节＝克隆 HEAD，身份行由 identity() 打印。\n第二行"""\n'
         "tee_to(LOGDIR / '00-run.log')\nprint('判定')\n", {"X"}, "X",
         "A2 代码行里没有身份发射点"),
        ("T12 正控制：docstring 提到身份行、代码里 tee 在前 print 在后 ⇒ 合格",
         '"""说明：本件在 tee 之后打印 基线字节。\n第二行"""\n'
         "tee_to(LOGDIR / '00-run.log')\nprint('基线字节：克隆 HEAD ' + head)\n", {"X"}, "X", ""),
        ("T13 另一条代码路径上的身份行不许替 tee 路径作证 ⇒ 顺序分支仍开火",
         "if args.check_tree:\n    identity(ROOT)\n    return do_check()\n"
         "tee_to(LOGDIR / '00-run.log')\nprint('判定')\n", {"X"}, "X", "顺序失效"),
        ("T14 驱动里有 `lambda: …` ⇒ 门不崩且照常判（正控制）",
         "HANDLERS = {'a': lambda: run()}\ntee_to(LOGDIR / '00-run.log')\nprint('基线字节')\n",
         {"X"}, "X", ""),
    ]
    failed = 0
    ran = 0

    def say(cond_ok: bool, msg: str) -> None:
        nonlocal ran, failed
        ran += 1
        if cond_ok:
            print(f"  ✓ {msg}")
        else:
            print(f"  ✗ {msg}")
            failed += 1

    for name, src, pairs, family, want in cases:
        ran += 1
        code = code_lines(src)
        bad = check(code, pairs, family) if code is not None else ["解析失败"]
        joined = " / ".join(bad)
        if want and want not in joined:
            print(f"  ✗ {name}：期望点名『{want}』，实际 {joined or '（判为合格）'}")
            failed += 1
        elif not want and bad:
            print(f"  ✗ {name}：正控制被判红：{joined}")
            failed += 1
        else:
            print(f"  ✓ {name}")

    global ROOT
    real_root = ROOT
    with tempfile.TemporaryDirectory() as td:
        try:
            ROOT = Path(td)
            empt = artifact_verdict("NoSuchFamily")
            say("无轮次目录" in empt[0],
                f"T15 族目录不存在 ⇒ A4 报『无轮次目录』（不是放行），实测 {empt[0]}")
            fam = Path(td) / LOGROOT / "X"
            (fam / "r1").mkdir(parents=True)
            (fam / "r1" / "00-run.log").write_text("判定：全杀\n", encoding="utf-8")
            got = artifact_verdict("X")
            say("缺身份行" in got[0],
                f"T16 最近一轮无身份行 ⇒ A4 报『缺身份行』，实测 {got[0]}")
            (fam / "r2").mkdir()
            (fam / "r2" / "00-run.log").write_text("基线字节：`abc1234`｜未入库字节 0 处\n",
                                                   encoding="utf-8")
            got = artifact_verdict("X")
            say("有身份行" in got[0],
                f"T17 正控制：最近一轮带身份行 ⇒ A4 放行，实测 {got[0]}")
            (fam / "closeout").mkdir()
            (fam / "closeout" / "00-run.log").write_text("判定：全杀\n", encoding="utf-8")
            got = artifact_verdict("X")
            say("有身份行" in got[0] and "r2" in got[1],
                "T35 带时间戳轮次优先（无戳的 `closeout` 不遮蔽真读数）"
                f"（应认 r2，实测 {got[0]}／{got[1]}）")
            named = Path(td) / LOGROOT / "Y"
            (named / "first-run").mkdir(parents=True)
            (named / "first-run" / "00-run.log").write_text("判定：全杀\n", encoding="utf-8")
            got = artifact_verdict("Y")
            say("缺身份行" in got[0] and "first-run" in got[1],
                "T36 全族无带戳轮次 ⇒ 回退名字序取 `first-run`"
                f"（实测 {got[0]}／{got[1]}）")
            flat = Path(td) / LOGROOT / "Z"
            flat.mkdir(parents=True)
            (flat / "K1.log").write_text("判定：杀掉\n", encoding="utf-8")
            got = artifact_verdict("Z")
            say("缺身份行" in got[0] and "平铺落点" in got[1],
                "T37 平铺落点按族目录内的文件实测（`R22-lanes` 那一形，不许报『无轮次目录』）"
                f"（实测 {got[0]}／{got[1]}）")
        finally:
            ROOT = real_root

    ex_src = "def prepare(tmp):\n    print('基线字节：克隆 HEAD ' + head)\n" \
             "def main():\n    tee_to(LOGDIR / '00-run.log')\n    prepare(tmp)\n"
    ex = [
        ("T18 正控制（P701 那一形）：发射在函数体内、调用点在 tee 之后 ⇒ 产物实测豁免'先后'",
         check(code_lines(ex_src), {"X"}, "X", order_cleared=True), []),
        ("T19 同一形状但产物没带着 ⇒ '先后'照旧红（豁免只认轴二的事实）",
         check(code_lines(ex_src), {"X"}, "X", order_cleared=False), ["顺序失效"]),
        ("T20 豁免不许顺手撤掉 A3：族无成对例外 ⇒ 仍红",
         check(code_lines(ex_src), set(), "X", order_cleared=True), ["A3 族"]),
        ("T21 豁免不许撤掉'根本没有发射点'：只有 tee ⇒ 仍红",
         check(code_lines("tee_to(LOGDIR / '00-run.log')\n"), {"X"}, "X",
               order_cleared=True), ["A2 代码行里没有身份发射点"]),
    ]
    for name, got, want in ex:
        ran += 1
        joined = " / ".join(got)
        if all(w in joined for w in want) and (want or not got):
            print(f"  ✓ {name}")
        else:
            print(f"  ✗ {name}：期望 {want}，实际 {joined or '（判为合格）'}")
            failed += 1

    ac = [
        ("T22 树里长出无驱动、无登记的族 ⇒ A5 开火（A4 从来不看它）",
         accounting({"X"}, {"Y": "非电池的理由"}, ["X", "Y", "Z"]), ["A5 族 `Z`"]),
        ("T23 正控制：每族要么有驱动要么有带理由的登记 ⇒ 合格",
         accounting({"X"}, {"Z": "一次性普查读数"}, ["X", "Z"]), []),
        ("T24 登记的族在树里已消失 ⇒ A5 开火（豁免条目过期）",
         accounting({"X"}, {"Z": "曾经的一次性读数"}, ["X"]), ["A5 非电池名单里的 `Z`"]),
        ("T25 理由为空 ⇒ A5 开火（拿空串关掉一格）",
         accounting(set(), {"Z": "   "}, ["Z"]), ["理由为空"]),
        ("T25b 同一族既有驱动又登记为非电池 ⇒ A5 开火（双身份）",
         accounting({"Z"}, {"Z": "既是电池又登记"}, ["Z"]), ["两种身份"]),
    ]
    for name, got, want in ac:
        ran += 1
        joined = " / ".join(got)
        if all(w in joined for w in want) and (want or not got):
            print(f"  ✓ {name}")
        else:
            print(f"  ✗ {name}：期望 {want}，实际 {joined or '（判为合格）'}")
            failed += 1
    ov_src = ("def prepare(clone):\n    tgt = clone / rel\n    shutil.copy2(src, tgt)\n"
              "tee_to(LOGDIR / '00-run.log')\n"
              "identity(ROOT, extra='｜本轮读私有克隆的 HEAD（来树未入库字节不进本轮读数）')\n")
    oc = [
        ("T26 覆盖来树字节却声明『不进本轮读数』⇒ A6 开火（假身份行，A4 量不到）",
         check(code_lines(ov_src), {"X"}, "X"), ["A6a 装架把来树文件覆盖进克隆"]),
        ("T27 正控制：同样有 copy2 装架，但身份行走 `overlay=` 现测份数 ⇒ A6 不开火",
         check(code_lines(ov_src.replace(
             "identity(ROOT, extra='｜本轮读私有克隆的 HEAD（来树未入库字节不进本轮读数）')",
             "identity(ROOT, overlay=files)")), {"X"}, "X"), []),
        ("T28 正控制：纯克隆 HEAD（无 copy2 装架）＋该声明 ⇒ A6 不开火（声明与机制相符）",
         check(code_lines(ov_src.replace("    shutil.copy2(src, tgt)\n", "    pass\n")),
               {"X"}, "X"), []),
        ("T29 该声明只在注释里 ⇒ 抹散文后不许凭它判红（防把改对了的驱动判坏）",
         check(code_lines(ov_src.replace("identity(ROOT, extra='｜本轮读私有克隆的 HEAD（来树未入库字节不进本轮读数）')",
                                         "identity(ROOT, overlay=files)  # 旧口径说不进本轮读数")),
               {"X"}, "X"), []),
    ]
    ovq_src = ("def prepare(clone):\n    tgt = clone / rel\n    shutil.copy2(src, tgt)\n"
               "tee_to(LOGDIR / '00-run.log')\nidentity(ROOT)\n")
    oc += [
        ("T30 覆盖来树字节、身份行无任何现测份数 ⇒ A6b 开火（读数无法复算）",
         check(code_lines(ovq_src), {"X"}, "X"), ["A6b"]),
        ("T31 正控制：同一装架，身份行走 `identity(..., overlay=...)` ⇒ A6b 不开火",
         check(code_lines(ovq_src.replace("identity(ROOT)", "identity(ROOT, overlay=mods)")),
               {"X"}, "X"), []),
        ("T32 正控制：手写行含『已在 HEAD n/N』的可复算量 ⇒ A6b 不开火",
         check(code_lines(ovq_src.replace("identity(ROOT)",
                                          "print(f'基线字节：本卡文件已在 HEAD {in_head}/{len(NEW)}')")),
               {"X"}, "X"), []),
        ("T33 正控制：打印『覆盖 {len(mods)} 个脏文件』⇒ A6b 不开火",
         check(code_lines(ovq_src.replace("identity(ROOT)",
                                          "print(f'基线字节：覆盖 {len(mods)} 个脏文件进克隆')")),
               {"X"}, "X"), []),
        ("T34 正控制：就地注码的 `copy2`（备份进 `bak/`，无克隆内落点）⇒ A6b 不开火",
         check(code_lines(ovq_src.replace("    tgt = clone / rel\n", "    tgt = bak / rel\n")),
               {"X"}, "X"), []),
    ]
    for name, got, want in oc:
        ran += 1
        joined = " / ".join(got)
        if all(w in joined for w in want) and (want or not got):
            print(f"  ✓ {name}")
        else:
            print(f"  ✗ {name}：期望 {want}，实际 {joined or '（判为合格）'}")
            failed += 1
    prose_src = ('"""上一轮的承诺见 docs/superpowers/specs/ledger/logs/b-phase/lane-5.md。\n'
                 '第二行"""\nLOGDIR = REPO / "docs/superpowers/specs/ledger/logs/R22-lanes"\n'
                 "tee_to(LOGDIR / '00-run.log')\n")
    dc = [
        ("T38 族名只从代码行取：docstring 里引用的**别人族**不算落点",
         families_of(code_lines(prose_src)), {"R22-lanes"}),
        ("T39 落点只写在 docstring／注释里 ⇒ 无代码内落点（不进 A1／A2，但必须进 `OFFTREE` 台账）",
         families_of(code_lines('"""一次性刀具：上一轮读数见 '
                                'docs/superpowers/specs/ledger/logs/b-phase/x.md。\n第二行"""\n'
                                "# docs/superpowers/specs/ledger/logs/b-phase/y.md\n"
                                "print(done)\n")), set()),
        ("T40 一枚驱动写两族 ⇒ 两族都进判据对象",
         families_of(code_lines(prose_src + 'OUT2 = "docs/superpowers/specs/ledger/logs/P803"\n')),
         {"R22-lanes", "P803"}),
    ]
    for name, got, want in dc:
        ran += 1
        if got == want:
            print(f"  ✓ {name}")
        else:
            print(f"  ✗ {name}：期望 {want}，实际 {got}")
            failed += 1

    multi_src = prose_src + 'OUT2 = "docs/superpowers/specs/ledger/logs/P803"\nidentity(ROOT)\n'
    mc = [
        ("T41 多族驱动里没开例外的第二族 ⇒ A3 逐族开火（不许拿第一族的例外放行）",
         check(code_lines(multi_src), {"R22-lanes"}, {"R22-lanes", "P803"}), ["A3 族 `P803`"]),
        ("T41b 正控制：两族都开了成对例外 ⇒ A3 不开火",
         check(code_lines(multi_src), {"R22-lanes", "P803"}, {"R22-lanes", "P803"}), []),
    ]
    for name, got, want in mc:
        ran += 1
        joined = " / ".join(got)
        if all(w in joined for w in want) and (want or not got):
            print(f"  ✓ {name}")
        else:
            print(f"  ✗ {name}：期望 {want}，实际 {joined or '（判为合格）'}")
            failed += 1

    fbd = {"mut_x.py": {"Fam"}}
    ok_debt = {"mut_x.py": ("Fam", "无身份发射点；该族产物按短语命中 0 份")}
    db = [
        ("T42 正控制：条目如实（族对得上、理由写实、产物实测仍缺）⇒ 台账不开火",
         debt_accounting(ok_debt, fbd, {"Fam": ("缺身份行", "")}, 1), []),
        ("T43 登记面超上界 ⇒ D0 开火（只许减不许增）",
         debt_accounting(ok_debt, fbd, {"Fam": ("缺身份行", "")}, 0), ["D0 债务登记"]),
        ("T44 条目对应的驱动已不在名单 ⇒ D1 开火（登记过期）",
         debt_accounting(ok_debt, {}, {"Fam": ("缺身份行", "")}, 5), ["D1 条目"]),
        ("T45 理由为空 ⇒ D2 开火",
         debt_accounting({"mut_x.py": ("Fam", "  ")}, fbd, {}, 5), ["D2 条目"]),
        ("T46 登记的族与驱动代码内落点不符 ⇒ D3 开火（指错对象）",
         debt_accounting({"mut_x.py": ("OtherFam", "理由写实")}, fbd, {}, 5), ["D3 条目"]),
        ("T47 该族最近一轮产物实测到身份行 ⇒ D4 开火（补齐了就必须删条目）",
         debt_accounting(ok_debt, fbd, {"Fam": ("有身份行", "读数见产物")}, 5), ["D4 条目"]),
    ]
    for name, got, want in db:
        ran += 1
        joined = " / ".join(got)
        if all(w in joined for w in want) and (want or not got):
            print(f"  ✓ {name}")
        else:
            print(f"  ✗ {name}：期望 {want}，实际 {joined or '（判为合格）'}")
            failed += 1

    cand = [Path("scripts/mut_in.py"), Path("scripts/mut_out.py")]
    ok_off = {"mut_out.py": "判读只印 stdout、代码内无树内落点"}
    ot = [
        ("T48 正控制：候选要么进门、要么如实登记 ⇒ 台账不开火",
         offtree_accounting(cand, {"mut_in.py"}, ok_off, 1), []),
        ("T49 盘上一枚既没进门也没登记 ⇒ O1 开火（静默排除就是本门的洞）",
         offtree_accounting(cand, {"mut_in.py"}, {}, 5), ["O1 `mut_out.py`"]),
        ("T50 登记面超上界 ⇒ O2 开火（只许减不许增）",
         offtree_accounting(cand, {"mut_in.py"}, ok_off, 0), ["O2 树外落点登记"]),
        ("T51 条目对应的驱动已不在盘上 ⇒ O3 开火（登记过期）",
         offtree_accounting([Path("scripts/mut_in.py")], {"mut_in.py"}, ok_off, 5), ["O3 条目"]),
        ("T52 条目里那枚已补代码内落点、自动进门 ⇒ O4 开火（补齐了就必须删条目）",
         offtree_accounting(cand, {"mut_in.py", "mut_out.py"}, ok_off, 5), ["O4 条目"]),
        ("T53 理由为空 ⇒ O5 开火（豁免不许留空条目）",
         offtree_accounting(cand, {"mut_in.py"}, {"mut_out.py": "  "}, 5), ["O5 条目"]),
    ]
    for name, got, want in ot:
        ran += 1
        joined = " / ".join(got)
        if all(w in joined for w in want) and (want or not got):
            print(f"  ✓ {name}")
        else:
            print(f"  ✗ {name}：期望 {want}，实际 {joined or '（判为合格）'}")
            failed += 1
    nm = [
        ("T58 调用只存在于对方树里的函数（`tip(clone)`，def 缺席）⇒ A7 开火",
         undefined_calls("def prepare(dst):\n"
                         '    print(f"基线字节：`{tip(dst)}`")\n'
                         "    return dst\n"),
         ["A7 第 2 行调用本文件里未定义的名字 `tip`"]),
        ("T59 正控制：本文件里定义的函数／内建／属性调用都不算悬空 ⇒ 不开火",
         undefined_calls("import re\n\n"
                         "def helper(v):\n    return v\n\n"
                         "def main(p):\n"
                         "    print(helper('x'), len('y'), re.compile('a'), p.read_text())\n"),
         []),
        ("T60 正控制：形参／局部 def／except as／global 登记的名字不误伤（名表取全树并集）",
         undefined_calls("import json\n\n"
                         "def run(fn, arg):\n"
                         "    def wrap(v):\n        return fn(v)\n"
                         "    try:\n        return wrap(json.loads(arg))\n"
                         "    except ValueError as exc:\n        return str(exc)\n"),
         []),
        ("T61 解析失败 ⇒ A7 点名『解析失败』而不是静默合格（向红偏置）",
         undefined_calls("def f(:\n"), ["A7 解析失败"]),
    ]
    for name, got, want in nm:
        ran += 1
        joined = " / ".join(got)
        if all(w in joined for w in want) and (want or not got):
            print(f"  ✓ {name}")
        else:
            print(f"  ✗ {name}：期望 {want}，实际 {joined or '（判为合格）'}")
            failed += 1
    print(f"===== 预检自测：现数 {ran} 格（跑过一格记一格，不写分组数），失败 {failed} 格 =====")
    return 1 if failed else 0


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--selftest", action="store_true", help="只跑内存反向格（不读仓库树）")
    ap.add_argument("--quiet-ok", action="store_true", help="全合格时只印末行")
    ap.add_argument("--no-artifact-axis", action="store_true",
                    help="只跑轴一（源码形状）：改驱动中途用，闭合判据仍靠默认两轴")
    args = ap.parse_args()
    if args.selftest:
        return selftest()

    pairs = gitignore_pairs()
    if not pairs:
        print("RED-UNNAMED：`.gitignore` 里一枚族的例外都没解析到 ⇒ 这道门没有判据对象")
        return 1
    ds = drivers()
    if not ds:
        print(f"RED-UNNAMED：scripts/ 下没有声明 `{LOGROOT}<族>` 落点的常驻驱动 ⇒ 名单枚举本身失守")
        return 1
    cands = candidates()

    bad = 0
    seen_families = []
    fam_by_driver = {}
    for p in ds:
        fams = families_of(code_lines(p.read_text(encoding="utf-8")) or [])
        fam_by_driver[p.name] = fams
        seen_families.extend(sorted(fams))
    deferred_families = {f for f, _ in DEFERRED.values()}
    verdicts = {f: artifact_verdict(f) for f in sorted(set(seen_families))}
    if args.no_artifact_axis:
        verdicts = {}

    for p in ds:
        text = p.read_text(encoding="utf-8")
        fams = fam_by_driver[p.name]
        label = ", ".join(sorted(fams)) or "未声明"
        code = code_lines(text)
        if code is None:
            bad += 1
            print(f"  ✗ {p.name}（族 {label}）\n        A0 解析失败（ast/tokenize）"
                  "⇒ 判据读不到代码行，向红偏置")
            continue
        if p.name in DEFERRED:
            fam, reason = DEFERRED[p.name]
            if not args.quiet_ok:
                print(f"  ⚠ {p.name}（族 {fam}）｜他人泳道债务登记：{reason}")
            continue
        cleared = any(verdicts.get(f, ("", ""))[0] == "有身份行" for f in fams)
        why = check(code, pairs, fams, order_cleared=cleared)
        if why:
            bad += 1
            print(f"  ✗ {p.name}（族 {label}）")
            for w in why:
                print(f"        {w}")
        else:
            emit_lines = [i for i, ln in code if EMIT.search(ln)]
            tee_lines = [i for i, ln in code if "tee_to(" in ln]
            waived = (cleared and tee_lines and max(emit_lines) < min(tee_lines))
            if not args.quiet_ok:
                print(f"  ✓ {p.name}（族 {label}）"
                      + ("｜顺序疑点已由最近一轮产物实测豁免（发射在函数体内、调用点在 tee 之后）"
                         if waived else ""))

    name_hits = 0
    for p in cands:
        for w in undefined_calls(p.read_text(encoding="utf-8")):
            bad += 1
            name_hits += 1
            print(f"  ✗ 名字轴 {p.name}：{w}")
    if not name_hits and not args.quiet_ok:
        print(f"  ✓ 名字轴 A7：{len(cands)} 枚候选逐枚 AST 名表对账，无悬空调用")

    for w in debt_accounting(DEFERRED, fam_by_driver, verdicts, DEFERRED_MAX):
        bad += 1
        print(f"  ✗ 债务台账 {w}")

    offtree_bad = offtree_accounting(cands, {p.name for p in ds}, OFFTREE, OFFTREE_MAX)
    for w in offtree_bad:
        bad += 1
        print(f"  ✗ 树外落点台账 {w}")
    if not offtree_bad and not args.quiet_ok:
        print(f"  ✓ 树外落点台账：{len(OFFTREE)} 枚（上界 {OFFTREE_MAX}）"
              f"｜候选 {len(cands)} 枚＝进门 {len(ds)} 枚＋登记 {len(OFFTREE)} 枚")

    on_disk = []
    if not args.no_artifact_axis:
        for family in sorted(set(seen_families)):
            verdict, note = verdicts[family]
            if family in deferred_families:
                if not args.quiet_ok:
                    print(f"  ⚠ 产物 A4〔{family}〕（债务登记）{note}")
                continue
            if verdict == "有身份行":
                if not args.quiet_ok:
                    print(f"  ✓ 产物 A4〔{family}〕{note}")
            else:
                bad += 1
                print(f"  ✗ 产物 A4〔{family}〕{note}")
        on_disk = tree_families()
        for w in accounting(set(seen_families), NOT_A_BATTERY, on_disk):
            bad += 1
            print(f"  ✗ {w}")
        if not args.quiet_ok:
            extra = sorted(set(on_disk) & set(NOT_A_BATTERY) - set(seen_families))
            print(f"  ✓ 归属 A5：磁盘 {len(on_disk)} 族＝驱动 {len(set(seen_families))} 族"
                  + (f"＋非电池登记 {len(extra)} 族（{', '.join(extra)}）" if extra else "，无未登记族"))

    print(f"===== 字节身份行门：{len(ds)} 枚驱动（成员现取）／"
          f"树外落点登记 {len(OFFTREE)} 枚（候选现数 {len(cands)} 枚）／"
          f"名字轴现数 {len(cands)} 枚／"
          f"{len(set(seen_families))} 族产物实测"
          + (f"／磁盘 {len(on_disk)} 族归属对账" if on_disk else "（产物轴未开")
          + f"，{bad} 项不合格 =====")
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main())
