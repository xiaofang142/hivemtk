#!/usr/bin/env python3
import os
import re
import subprocess
import sys

EXCLUDE = ("node_modules", "dist", "pg_data", "internal-docs")
LINK = re.compile(r"\[[^\]]*\]\(\s*([^)\s]+)(?:\s+[\"'][^\"']*[\"'])?\s*\)")


def main(root):
    tracked = set(subprocess.run(
        ["git", "-C", root, "-c", "core.quotePath=false", "ls-files", "-z"],
        capture_output=True, text=True, check=True).stdout.split("\0"))
    broken = []
    md_files = sorted(fp for fp in tracked if fp.endswith(".md"))
    n = 0
    deleted = []
    for rel in md_files:
        if any(rel.startswith(e + "/") or "/" + e + "/" in "/" + rel for e in EXCLUDE):
            continue
        fp = os.path.abspath(os.path.join(root, rel))
        if not os.path.isfile(fp):
            deleted.append(rel)
            continue
        n += 1
        fence = False
        for lineno, line in enumerate(open(fp, encoding="utf-8", errors="replace"), 1):
            if re.match(r"^\s*(```|~~~)", line):
                fence = not fence
                continue
            if fence:
                continue
            for m in LINK.finditer(line):
                tgt = m.group(1)
                if re.match(r"^[a-zA-Z][a-zA-Z0-9+.-]*:", tgt) or tgt.startswith("#"):
                    continue
                if "${" in tgt or "{{" in tgt or "<" in tgt or "`" in tgt:
                    continue
                path = tgt.partition("#")[0].partition("?")[0]
                if not path:
                    continue
                cand = os.path.normpath(os.path.join(os.path.dirname(fp), path))
                relc = os.path.relpath(cand, root).replace(os.sep, "/")
                if relc.startswith(".."):
                    why = "跨出仓库（CI checkout 里没有对端仓）"
                elif relc in tracked:
                    continue
                elif any(t.startswith(relc.rstrip("/") + "/") for t in tracked):
                    continue
                elif os.path.exists(cand):
                    why = "本地存在但未纳入版本控制（.gitignore 或从未 add）"
                else:
                    why = "仓库内不存在"
                broken.append((rel, lineno, tgt, relc, why))
    print(f"──── 扫描 {n} 个 md（CI 口径：只认 git 索引）────")
    if deleted:
        print(f"──── 跳过 {len(deleted)} 个「索引里有、工作区已删」的 md（提交删除后本行消失）────")
        for rel in sorted(deleted)[:10]:
            print(f"    · {rel}")
        if len(deleted) > 10:
            print(f"    · …其余 {len(deleted) - 10} 个")
    for f, l, t, c, why in sorted(broken):
        print(f"  ❌ {f}:{l} → {t}\n        {why}｜解析为 {c}")
    print(f"──── 断链 {len(broken)} 处 ────")
    return 1 if broken else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1] if len(sys.argv) > 1 else "."))
