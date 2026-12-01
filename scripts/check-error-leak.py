#!/usr/bin/env python3

from __future__ import annotations

import argparse
from collections import Counter
import json
import pathlib
import re
import sys

BASELINE = pathlib.Path(__file__).with_suffix(".baseline")
ERROR_CALL = re.compile(r"\.\s*Error\s*\(\s*\)")
TOKENS = re.compile(r'//[^\n]*|/\*.*?\*/|"(?:\\.|[^"\\])*"|\'(?:\\.|[^\'\\])*\'|`[^`]*`|\s+|.', re.S)


def strip_comments_and_strings(src: str) -> str:
    out = list(src)
    i = 0
    n = len(src)
    while i < n:
        ch = src[i]
        if ch == "/" and i + 1 < n and src[i + 1] == "/":
            while i < n and src[i] != "\n":
                out[i] = " "
                i += 1
            continue
        if ch == "/" and i + 1 < n and src[i + 1] == "*":
            out[i] = out[i + 1] = " "
            i += 2
            while i + 1 < n and not (src[i] == "*" and src[i + 1] == "/"):
                if src[i] != "\n":
                    out[i] = " "
                i += 1
            if i + 1 < n:
                out[i] = out[i + 1] = " "
                i += 2
            continue
        if ch in ('"', "'", "`"):
            quote = ch
            out[i] = " "
            i += 1
            while i < n:
                if quote != "`" and src[i] == "\\":
                    out[i] = " "
                    if i + 1 < n:
                        out[i + 1] = " "
                    i += 2
                    continue
                if src[i] == quote:
                    out[i] = " "
                    i += 1
                    break
                if src[i] != "\n":
                    out[i] = " "
                i += 1
            continue
        i += 1
    return "".join(out)


def find_calls(masked: str, name: str):
    pattern = re.compile(r"\b" + name + r"\s*\(")
    pos = 0
    while True:
        match = pattern.search(masked, pos)
        if match is None:
            return
        idx = match.start()
        open_idx = match.end() - 1
        depth = 0
        end = -1
        for j in range(open_idx, len(masked)):
            if masked[j] == "(":
                depth += 1
            elif masked[j] == ")":
                depth -= 1
                if depth == 0:
                    end = j
                    break
        if end < 0:
            return
        yield idx, end, masked[open_idx + 1 : end]
        pos = end + 1


def split_args(s: str) -> list[str]:
    out, cur, depth = [], [], 0
    for ch in s:
        if ch in "([{":
            depth += 1
        elif ch in ")]}":
            depth -= 1
        if ch == "," and depth == 0:
            out.append("".join(cur))
            cur = []
            continue
        cur.append(ch)
    if cur:
        out.append("".join(cur))
    return out


def canonical_call(src: str) -> str:
    return "".join(token for token in TOKENS.findall(src)
                   if not token.isspace() and not token.startswith(("//", "/*")))


def scan(target: pathlib.Path):
    root = target / "internal"
    if not root.is_dir():
        raise ValueError(f"源码目录不存在：{root}")
    violations: list[str] = []
    findings = []
    for path in sorted(root.rglob("*.go")):
        if path.name.endswith("_test.go"):
            continue
        if "/pkg/utils/response/" in str(path) or "/utils/response/" in str(path):
            continue
        src = path.read_text(encoding="utf-8")
        masked = strip_comments_and_strings(src)
        for name in ("ErrorFromDB", "ErrorWithBusinessCode"):
            for start, _end, args_text in find_calls(masked, name):
                args = split_args(args_text)
                if name == "ErrorFromDB":
                    payload = args[2:]
                else:
                    if len(args) < 3 or "CodeInternal" not in args[1]:
                        continue
                    payload = args[2:]
                if any(ERROR_CALL.search(a) for a in payload):
                    line = src[:start].count("\n") + 1
                    violations.append(f"{path}:{line}: {name} 实参含 .Error()")
        for start, end, args_text in find_calls(masked, r"response\s*\.\s*\w+"):
            if any(ERROR_CALL.search(a) for a in split_args(args_text)[1:]):
                findings.append((path.relative_to(target).as_posix(),
                                 canonical_call(src[start:end + 1]),
                                 src[:start].count("\n") + 1))
    return violations, findings


def load_baseline(path: pathlib.Path) -> Counter:
    entries = Counter()
    for line, text in enumerate(path.read_text(encoding="utf-8").splitlines(), 1):
        if not text.strip() or text.startswith("#"):
            continue
        try:
            name, count, encoded = text.split("\t", 2)
            call = json.loads(encoded)
            count = int(count)
            if not name.startswith("internal/") or not isinstance(call, str) or not call or count < 1:
                raise ValueError("路径/次数/调用无效")
            key = (name, call)
            if key in entries:
                raise ValueError("重复基线项")
            entries[key] = count
        except (ValueError, TypeError) as exc:
            raise ValueError(f"基线格式错误 {path}:{line}: {exc}") from exc
    return entries


def main(argv=None) -> int:
    parser = argparse.ArgumentParser(description="S-36/AUD-05 原始错误响应检查")
    parser.add_argument("target", nargs="?", type=pathlib.Path, default=pathlib.Path("."))
    parser.add_argument("--baseline", type=pathlib.Path, default=BASELINE)
    args = parser.parse_args(argv)
    try:
        violations, findings = scan(args.target)
        baseline = load_baseline(args.baseline)
    except (OSError, ValueError) as exc:
        print(f"❌ S-36/AUD-05 无有效读数：{exc}")
        return 2
    actual = Counter((path, call) for path, call, _line in findings)
    added, stale = actual - baseline, baseline - actual
    if violations:
        print("❌ S-36 门禁：controller 把 .Error() 原文放进对外错误文案/data")
        for v in violations:
            print("  " + v)
    if added:
        print(f"❌ AUD-05 新增原始错误回显 {sum(added.values())} 处（不允许用存量总数抵销）")
        for (path, call), count in sorted(added.items()):
            lines = [str(line) for p, c, line in findings if (p, c) == (path, call)]
            print(f"  {path}:{','.join(lines)}: +{count} {call}")
    if stale:
        print(f"❌ AUD-05 陈旧基线 {sum(stale.values())} 处：已修项须同步删减，不能预留额度")
        for (path, call), count in sorted(stale.items()):
            print(f"  {path}: -{count} {call}")
    if violations or added or stale:
        return 1
    print("✅ S-36 门禁通过：未把 .Error() 放进 ErrorFromDB/CodeInternal")
    print(f"AUD-05 棘轮通过：存量 {sum(actual.values())} 处/{len({p for p, _c in actual})} 文件，新增 0；存量仍待逐项整改")
    return 0


if __name__ == "__main__":
    sys.exit(main())
