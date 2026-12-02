#!/usr/bin/env python3

from __future__ import annotations

import argparse
import re
import sys
from pathlib import Path

try:
    import yaml
except ImportError:  # pragma: no cover
    print("❌ 需要 PyYAML（pip install pyyaml）；本门不降级为跳过", file=sys.stderr)
    raise SystemExit(2)

WORKFLOW = ".github/workflows/user-server-ci.yml"
PROD_POOL = "user-server/internal/config/server.go"
TEST_POOL = "user-server/internal/pkg/testutil/testdb.go"
CAP_RE = re.compile(r"max_connections=(\d+)")
PROBE = "show max_connections"


def norm(node):
    if isinstance(node, dict):
        return {("on" if k is True else k): norm(v) for k, v in node.items()}
    if isinstance(node, list):
        return [norm(x) for x in node]
    return node


def pool_bound(repo, rel, pattern, shape):
    path = repo / rel
    if not path.is_file():
        print(f"❌ 读不到 {rel}（源文件缺失 ⇒ 判据无法计算，按未跑过处理）", file=sys.stderr)
        return None
    m = re.search(pattern, path.read_text(encoding="utf-8"))
    if not m:
        print(f"❌ {rel} 里没有 {shape} 这个形状 ⇒ 池上界读不出来，按未跑过处理", file=sys.stderr)
        return None
    return int(m.group(1))


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--repo", default=".")
    args = ap.parse_args()
    repo = Path(args.repo).resolve()

    wf_path = repo / WORKFLOW
    if not wf_path.is_file():
        print(f"❌ 找不到 {WORKFLOW} ⇒ 本门什么都没测到（rc=2，不是绿）", file=sys.stderr)
        return 2
    raw = wf_path.read_text(encoding="utf-8")
    doc = norm(yaml.safe_load(raw) or {})
    jobs = doc.get("jobs") or {}

    prod_bound = pool_bound(repo, PROD_POOL,
                            r"DefaultPoolConfig\s*=\s*PoolConfig\{[^}]*?MaxOpenConns:\s*(\d+)",
                            "DefaultPoolConfig…MaxOpenConns")
    test_bound = pool_bound(repo, TEST_POOL, r"testDBMaxOpenConns\s*=\s*(\d+)",
                            "testDBMaxOpenConns")
    if prod_bound is None or test_bound is None:
        return 2
    floor = prod_bound + test_bound

    services_with_pg, declared, measured, problems = 0, [], 0, []

    for job_name, job in jobs.items():
        if not isinstance(job, dict):
            continue
        svc = (job.get("services") or {}).get("postgres")
        steps = job.get("steps") or []
        probes = [s for s in steps if isinstance(s, dict) and PROBE in str(s.get("run") or "")]
        if not isinstance(svc, dict):
            if probes:
                print(f"  · 作业 {job_name} 没有 postgres 服务却带现测步骤（不影响判据，仅登记）")
            continue
        services_with_pg += 1

        cmd = svc.get("command")
        cap = CAP_RE.search(cmd) if isinstance(cmd, str) else None
        if cap is None:
            problems.append(f"C1 作业 {job_name} 的 services.postgres 没有显式名额"
                            f"（command={cmd!r}）⇒ 容器会用镜像默认 100")
        else:
            declared.append((job_name, int(cap.group(1))))

        if not probes:
            problems.append(f"C3 作业 {job_name} 带 postgres 服务却没有现测 `{PROBE}` 的步骤"
                            "⇒ YAML 里写的名额从没被验证过容器真的起来了")
            continue
        measured += 1
        body = str(probes[0].get("run") or "")
        if "!=" not in body or "max_connections=" not in body:
            problems.append(f"C4 作业 {job_name} 的现测步骤只印不判：既没把实测值与声明值比对的"
                            " `!=`，也没从本工作流派生声明值 ⇒ 名额漂了不会红")

    values = sorted({v for _, v in declared})
    if len(values) > 1:
        problems.append("C2 各作业声明的名额不等："
                        + "、".join(f"{j}={v}" for j, v in declared)
                        + " ⇒ 低的那几枚作业仍在 100 名额上跑，53300 只会红一部分作业，最难归因")
    for job_name, value in declared:
        if value < floor:
            problems.append(f"C5 作业 {job_name} 声明名额 {value} < 代码侧池上界之和 {floor}"
                            f"（生产默认 MaxOpenConns {prod_bound} ＋ 测试夹具 {test_bound}）")
    text_caps = CAP_RE.findall(raw)
    if len(text_caps) != len(declared):
        problems.append(f"C6 全文有 {len(text_caps)} 处 `max_connections=<数字>`，服务块只声明 {len(declared)} 处"
                        "⇒ 现测步骤那枚 `grep -m1` 会派生出错的 want（注释里举的例子也算一处）")

    print(f"postgres 服务 {services_with_pg} 处 · 显式名额声明 {len(declared)} 处 · "
          f"现测步骤 {measured} 处 · 代码侧下限 {floor}")
    if services_with_pg and len(declared) != services_with_pg:
        problems.append(f"C1 汇总：{services_with_pg} 枚 postgres 服务里只有 {len(declared)} 枚声明了名额")
    if services_with_pg and measured != services_with_pg:
        problems.append(f"C3 汇总：{services_with_pg} 枚 postgres 服务里只有 {measured} 枚作业现测了名额")

    if problems:
        for p in problems:
            print(f"✗ {p}", file=sys.stderr)
        return 1
    print("✅ 名额声明／现测／池上界三者同源，CI 侧不会再以 53300 的形态把红留给别人")
    return 0


if __name__ == "__main__":
    sys.exit(main())
