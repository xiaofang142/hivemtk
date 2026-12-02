#!/usr/bin/env python3
import pathlib
import sys

ROOT = pathlib.Path(__file__).resolve().parents[1] / "user-server" / "internal"
EXCLUDE_PARTS = {"migration"}

PATTERNS = ("fmt.Print", "log.Print", "log.Fatal", "log.Panic",
            "os.Stdout.Write", "os.Stderr.Write")

hits = []
scanned = 0
for p in ROOT.rglob("*.go"):
    if p.name.endswith("_test.go"):
        continue
    if EXCLUDE_PARTS.intersection(p.parts):
        continue
    scanned += 1
    for i, line in enumerate(p.read_text(encoding="utf-8").splitlines(), 1):
        if line.lstrip().startswith("//"):
            continue
        for pat in PATTERNS:
            if pat in line:
                hits.append(f"{p.relative_to(ROOT)}:{i}: [{pat}] {line.strip()}")

if "--self-test" in sys.argv:
    hits.append("PROBE: fmt.Println(\"injected\")")

if hits:
    print(f"check-stdout-print: {len(hits)} 处 stdout/stdlib-log 直出（应改 logger.*）：", file=sys.stderr)
    print("\n".join(hits), file=sys.stderr)
    sys.exit(1)
print(f"check-stdout-print: 0 hit（扫描 {scanned} 文件；migration/cmd/_test/注释按口径排除；"
      f"模式 fmt.Print*/log.Print*/log.Fatal*/log.Panic*/os.Stdout|Stderr.Write）")
