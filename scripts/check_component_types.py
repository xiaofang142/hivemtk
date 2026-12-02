#!/usr/bin/env python3

import os
import re
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from path_guard import safe_resolve

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
DTS = os.path.join(ROOT, 'user-web', 'src', 'types', 'components.d.ts')

LOCAL_IMPORT = re.compile(r"^(\s*)(\w+):\s*typeof import\('(\./\.\./[^']+)'\)\['default'\]\s*$")


def main():
    if not os.path.isfile(DTS):
        print("❌ 找不到 %s" % DTS)
        return 2

    with open(DTS, encoding='utf-8') as f:
        lines = f.readlines()

    dts_path = safe_resolve(DTS, ROOT, allow_absolute=True)
    base = os.path.dirname(dts_path)
    dangling = []
    for i, line in enumerate(lines):
        m = LOCAL_IMPORT.match(line.rstrip('\n'))
        if not m:
            continue
        rel = m.group(3)
        full = os.path.realpath(os.path.join(base, rel))
        if os.path.commonpath([ROOT, full]) != ROOT:
            raise ValueError(f"组件声明路径越出仓库: {rel!r}")
        if not os.path.exists(full):
            dangling.append((i, m.group(2), rel))

    if not dangling:
        print("✅ components.d.ts 无悬空声明（共 %d 条本地组件声明全部命中文件）"
              % len([l for l in lines if LOCAL_IMPORT.match(l.rstrip('\n'))]))
        return 0

    print("❌ components.d.ts 有 %d 条声明指向已删除的组件：" % len(dangling))
    for i, name, rel in dangling:
        print("   行 %d: %s -> %s" % (i + 1, name, rel))

    if '--fix' in sys.argv:
        keep = [l for i, l in enumerate(lines) if i not in {d[0] for d in dangling}]
        with open(safe_resolve(DTS, ROOT, allow_absolute=True), 'w', encoding='utf-8') as f:
            f.writelines(keep)
        print("✅ 已删除 %d 行悬空声明（建议随后执行 npm run 类型生成以确认）" % len(dangling))
        return 0

    print("\n修复方式：")
    print("  ① 重新生成：npm run build 后由 unplugin-vue-components 重写（视项目脚本而定）")
    print("  ② 直接删行：python3 scripts/check_component_types.py --fix")
    return 1


if __name__ == '__main__':
    sys.exit(main())
