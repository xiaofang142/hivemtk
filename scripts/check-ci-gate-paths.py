#!/usr/bin/env python3

from __future__ import annotations

import argparse
import os
import re
import sys
from pathlib import Path

try:
    import yaml
except ImportError:
    print("ENV-BROKEN：缺 PyYAML（判据无法解析工作流，本趟未判定）", file=sys.stderr)
    sys.exit(2)

STEP_SCRIPT = re.compile(r"(?:^|[\s\"'&|(])((?:scripts|[\w.\-/]+)/[\w.\-]+\.(?:py|sh))\b")
STEP_MAKE = re.compile(r"(?:^|[\s;&|(])make[ \t]+([a-z][a-z0-9_-]*)")
MAKE_RULE = re.compile(r"^([A-Za-z0-9_.-]+):", re.M)
MAKEFILE_NEEDLE = "Makefile"
JUDGMENT_FILE = re.compile(r"[\w.\-]+\.(?:baseline|registry)\b")
DOC_INPUT = re.compile(r"[\w.\-/]+\.md\b")


def paths_of(handler: dict | None) -> tuple[bool, list[str]]:
    if not isinstance(handler, dict):
        return False, []
    p = handler.get("paths")
    if p is None:
        return True, []
    return True, [str(x) for x in p]


def covered(needle: str, patterns: list[str]) -> bool:
    for pat in patterns:
        if pat == needle:
            return True
        if pat.endswith("/**") and needle.startswith(pat[: -len("/**")] + "/"):
            return True
    return False


def without_comment_lines(block: str) -> str:
    return "\n".join(
        "" if line.lstrip().startswith("#") else line for line in block.splitlines()
    )


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--repo", default=".", help="仓库根（用于推导 .github/workflows 与 scripts）")
    args = ap.parse_args()

    root = Path(os.path.abspath(args.repo))
    wdir = root / ".github" / "workflows"
    if not wdir.is_dir():
        print(f"❌ 工作流目录不存在：{wdir}（没跑过，不是绿）", file=sys.stderr)
        return 2

    wfiles = sorted(p for p in wdir.iterdir() if p.suffix in (".yml", ".yaml"))
    if not wfiles:
        print("❌ 零个工作流文件被扫到（SKIP 不算 PASS）", file=sys.stderr)
        return 2

    sites = 0
    make_sites = 0
    derived_total = 0
    doc_inputs = 0
    ignore_sites = 0
    problems: list[str] = []
    notes: list[str] = []

    mkfile = root / MAKEFILE_NEEDLE
    make_defined: set[str] | None = None
    if mkfile.is_file():
        make_defined = set(MAKE_RULE.findall(mkfile.read_text(encoding="utf-8", errors="replace")))

    for wf in wfiles:
        try:
            doc = yaml.safe_load(wf.read_text(encoding="utf-8"))
        except Exception as exc:  # noqa: BLE001
            problems.append(f"{wf.name}: YAML 解析失败 ⇒ {exc}")
            continue
        if not isinstance(doc, dict):
            problems.append(f"{wf.name}: 顶层不是映射")
            continue
        trig = doc.get("on", doc.get(True))
        if not isinstance(trig, dict):
            notes.append(f"{wf.name}: 无触发器，跳过")
            continue
        for ev in ("push", "pull_request"):
            if "paths-ignore" in (trig.get(ev) or {}):
                ignore_sites += 1

        handlers = {ev: paths_of(trig.get(ev)) for ev in ("push", "pull_request")}

        for job_id, job in (doc.get("jobs") or {}).items():
            if not isinstance(job, dict):
                continue
            for step in job.get("steps") or []:
                if not isinstance(step, dict):
                    continue
                run = step.get("run")
                if not isinstance(run, str):
                    continue
                for gate in sorted(set(STEP_SCRIPT.findall(run))):
                    gate_path = root / gate
                    if not gate_path.is_file():
                        notes.append(f"{wf.name}:{job_id} 引用 {gate} 不在磁盘上（不判定）")
                        continue
                    sites += 1
                    required = [gate]
                    src = gate_path.read_text(encoding="utf-8", errors="replace")
                    for name in sorted(set(JUDGMENT_FILE.findall(src))):
                        cand = gate_path.parent / name
                        if not cand.is_file():
                            cand = root / "scripts" / name
                        if cand.is_file():
                            required.append(cand.relative_to(root).as_posix())
                    for name in sorted(set(DOC_INPUT.findall(src))):
                        if (root / name).is_file():
                            doc_inputs += 1
                    derived_total += len(required) - 1

                    for ev, (present, pats) in handlers.items():
                        if not present:
                            continue
                        if not pats:
                            notes.append(f"{wf.name}:{job_id} [{ev}] 无 paths 过滤⇒每次触发（{gate} 天然被覆盖）")
                            continue
                        for need in required:
                            if not covered(need, pats):
                                problems.append(
                                    f"{wf.name} 的 {ev}.paths 缺 `{need}`"
                                    f"（该路径被作业 {job_id} 的步骤实际执行 ⇒ 改它不会重跑这道门）"
                                )

                for target in sorted(set(STEP_MAKE.findall(without_comment_lines(run)))):
                    if make_defined is None:
                        problems.append(
                            f"{wf.name} 的 {job_id} 调用 `make {target}`，但仓根没有 {MAKEFILE_NEEDLE}"
                        )
                        continue
                    if target not in make_defined:
                        problems.append(
                            f"{wf.name} 的 {job_id} 调用 `make {target}`，"
                            f"而 {MAKEFILE_NEEDLE} 里没有这条目标（改了名没同步 CI ⇒ 这一步会在 runner 上炸）"
                        )
                        continue
                    make_sites += 1
                    for ev, (present, pats) in handlers.items():
                        if not present:
                            continue
                        if not pats:
                            notes.append(
                                f"{wf.name}:{job_id} [{ev}] 无 paths 过滤⇒每次触发（{MAKEFILE_NEEDLE} 天然被覆盖）"
                            )
                            continue
                        if not covered(MAKEFILE_NEEDLE, pats):
                            problems.append(
                                f"{wf.name} 的 {ev}.paths 缺 `{MAKEFILE_NEEDLE}`"
                                f"（`make {target}` 由作业 {job_id} 实际执行 ⇒ 改配方不会重跑这道门）"
                            )

    print(f"工作流 {len(wfiles)} 份 · 门站点 {sites} 处 · make 站点 {make_sites} 处（判据 {MAKEFILE_NEEDLE}）"
          f" · 派生判据文件 {derived_total} 份"
          f" · 输入面 md 引用 {doc_inputs} 处（不要求进 paths）· paths-ignore 站点 {ignore_sites}")
    for n in sorted(set(notes)):
        print(f"  · {n}")
    if problems:
        print("❌ 触发面缺口：")
        for p in sorted(set(problems)):
            print(f"   {p}")
        return 1
    print("绿：每个被作业实际执行的门，其判据文件都在触发 paths 里（或该事件本就无过滤）")
    return 0


if __name__ == "__main__":
    sys.exit(main())
