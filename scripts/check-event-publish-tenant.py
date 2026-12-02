#!/usr/bin/env python3

from __future__ import annotations

import os
import re
import sys
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent
SCAN_ROOT = Path(os.environ.get("EVENT_PUBLISH_SCAN_ROOT") or (REPO / "user-server" / "internal"))
SELF_PKG = (REPO / "user-server" / "internal" / "event").resolve()

FORBIDDEN = (
    (re.compile(r"\bevent\.Publish\("), "event.Publish(", "event.PublishCtx(ctx, topic, payload)"),
    (re.compile(r"\.Publish\(event\.Event\{"), ".Publish(event.Event{", "event.PublishEventCtx(ctx, evt)"),
)


def iter_go_sources():
    for path in sorted(SCAN_ROOT.rglob("*.go")):
        if path.name.endswith("_test.go"):
            continue
        if path.resolve().is_relative_to(SELF_PKG):
            continue
        if any(part in ("vendor", "node_modules") for part in path.parts):
            continue
        yield path


def rel_path(path: Path) -> str:
    try:
        return path.relative_to(REPO).as_posix()
    except ValueError:
        return str(path)


def scan() -> list[str]:
    problems: list[str] = []
    for path in iter_go_sources():
        rel = rel_path(path)
        try:
            text = path.read_text(encoding="utf-8", errors="replace")
        except OSError as exc:
            problems.append("%s 读取失败：%s" % (rel, exc))
            continue
        for lineno, line in enumerate(text.splitlines(), 1):
            stripped = line.lstrip()
            if stripped.startswith("//"):
                continue
            for regex, shape, fix in FORBIDDEN:
                if regex.search(line):
                    problems.append(
                        "%s:%d 使用了 %s（租户不会被盖章）—— 改用 %s" % (rel, lineno, shape, fix)
                    )
    return problems


def main() -> int:
    if not SCAN_ROOT.is_dir():
        print("✗ 扫描根不存在：%s（rc=2：区分「没扫」与「零命中」）" % SCAN_ROOT, file=sys.stderr)
        return 2
    problems = scan()
    if problems:
        print("── 事件发布租户门（FAILED）──")
        for p in problems:
            print("  " + p)
        print()
        print("判据说明见脚本头注释；盖章函数：user-server/internal/event/bus.go 的 StampTenantFromCtx。")
        return 1
    scanned = sum(1 for _ in iter_go_sources())
    print("OK event-publish-tenant：%d 个文件，未发现裸发布口（租户统一由 PublishCtx 盖章）" % scanned)
    return 0


if __name__ == "__main__":
    sys.exit(main())
