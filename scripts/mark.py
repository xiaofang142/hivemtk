#!/usr/bin/env python3
import argparse
import re
import sys

from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
LIST = ROOT / "router-list.md"

ROW_RE = re.compile(r"^\| (\d+) \|")


def load_rows():
    lines = LIST.read_text(encoding="utf-8").splitlines()
    rows = {}
    for i, ln in enumerate(lines):
        m = ROW_RE.match(ln)
        if m:
            rows[int(m.group(1))] = i
    return lines, rows


def split_cells(line):
    return line.split("|")


def join_cells(cells):
    return "|".join(cells)


def main():
    ap = argparse.ArgumentParser(description="router-list.md 行级状态/证据维护")
    ap.add_argument("row", nargs="?", type=int, help="清单行号（第一列 # 值）")
    ap.add_argument("--status", choices=["x", "~", "!", " ", ""], help="目标状态标记")
    ap.add_argument("--note", help="追加到行末的轮次证据（原样追加，前置 ；分隔）")
    ap.add_argument("--stats", action="store_true", help="打印状态统计")
    ap.add_argument("--show", action="store_true", help="打印该行当前内容")
    args = ap.parse_args()

    lines, rows = load_rows()

    if args.stats:
        counts = {"x": 0, "~": 0, "!": 0, " ": 0}
        for i in rows.values():
            cells = split_cells(lines[i])
            if len(cells) > 2:
                raw = cells[2].strip()
                key = raw.strip("[]") if raw.startswith("[") else (raw or " ")
                counts[key if key in counts else " "] += 1
        print(f"总计 {len(rows)} 行：[x]={counts['x']} [~]={counts['~']} [!]={counts['!']} [ ]={counts[' ']}")
        return

    if args.row is None:
        ap.error("需要行号或 --stats")
    if args.row not in rows:
        sys.exit(f"行号 {args.row} 不在清单中（1..{max(rows)}）")
    idx = rows[args.row]
    cells = split_cells(lines[idx])
    if len(cells) < 10:
        sys.exit(f"行 {args.row} 列数异常（{len(cells)-2} 列），拒绝盲改")

    if args.show:
        print(lines[idx])
        return

    changed = False
    if args.status is not None:
        old = cells[2].strip()
        s = args.status.strip()
        cells[2] = f" [{s}] " if s else " [ ] "
        if old != cells[2].strip():
            changed = True
    if args.note:
        last = len(cells) - 2
        tail = cells[last].rstrip()
        if args.note in tail:
            print("note 已存在，跳过（幂等）")
        else:
            sep = "" if tail.endswith(("；", ";", "|")) or not tail else "；"
            cells[last] = (tail + sep + args.note) if tail else args.note
            changed = True

    if not changed:
        print("无改动（未给 --status/--note）")
        return

    lines[idx] = join_cells(cells)
    LIST.write_text("\n".join(lines) + "\n", encoding="utf-8")
    print(f"行 {args.row} 已更新：")
    print(lines[idx][:300] + ("…" if len(lines[idx]) > 300 else ""))


if __name__ == "__main__":
    main()
