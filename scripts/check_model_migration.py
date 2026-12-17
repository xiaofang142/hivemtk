#!/usr/bin/env python3

import os
import re
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
USER_SERVER = os.path.join(ROOT, 'user-server')
MIGRATE = os.path.join(USER_SERVER, 'internal', 'pkg', 'db', 'migrate.go')

ALLOWLIST = {
    'EmailAccountRow': '与 EmailAccount 同表 email_accounts，后者已登记',
    'IntentLog': 'intent_records 的列映射视图，刻意不进 AutoMigrate（见 TEST-03 / DB-06）',

    'AgentKBBinding': 'migrations/*.sql 建表',
    'CustomerRFM': 'migrations/*.sql 建表',
    'KnowledgeBase': 'migrations/*.sql 建表',
    'SLAPolicy': 'migrations/*.sql 建表',
    'SLAViolation': 'migrations/*.sql 建表',
    'WechatAccount': 'migrations/*.sql 建表',

    'CardAccess': '库中无 card_accesses 表，死模型',
    'DailyCardUVStats': '库中无 daily_card_uv_stats 表，死模型',
    'WechatMessage': '库中无 wechat_messages 表，死模型',
}

SKIP_DIRS = {'vendor', 'node_modules', '.git', 'dist', 'build'}

MODEL_TABLE_VIEWS = {
    'ProfileEvidencePolicy': 'AgentQualityPolicy',
    'ProfileTagReceipt': 'AgentQualityReceipt',
}

TYPE_STRUCT = re.compile(r'^type\s+(\w+)\s+struct\s*\{', re.M)
TABLE_NAME = re.compile(r'func\s+\(\s*(?:\w+|\*?\w+)\s*\*?(\w+)\s*\)\s*TableName\s*\(')
REGISTERED_QUALIFIED = re.compile(r'&(\w+)\.(\w+)\{\}')
REGISTERED_BARE = re.compile(r'&(\w+)\{\}')


def iter_go_files(base):
    for dirpath, dirnames, filenames in os.walk(base):
        dirnames[:] = [d for d in dirnames if d not in SKIP_DIRS]
        for fn in sorted(filenames):
            if fn.endswith('.go'):
                yield os.path.join(dirpath, fn)


def struct_bodies(text):
    for m in TYPE_STRUCT.finditer(text):
        name = m.group(1)
        i = m.end() - 1
        depth = 0
        for j in range(i, len(text)):
            if text[j] == '{':
                depth += 1
            elif text[j] == '}':
                depth -= 1
                if depth == 0:
                    yield name, text[i:j + 1]
                    break


def collect_models():
    out = {}
    for path in iter_go_files(USER_SERVER):
        if path.endswith('_test.go'):
            continue
        try:
            with open(path, encoding='utf-8') as source:
                text = source.read()
        except (OSError, UnicodeDecodeError):
            continue
        if 'gorm:"' not in text and 'TableName(' not in text:
            continue
        table_names = set(TABLE_NAME.findall(text))
        for name, body in struct_bodies(text):
            if 'gorm:"' not in body and name not in table_names:
                continue
            if 'primaryKey' not in body and name not in table_names:
                continue
            out.setdefault(name, os.path.relpath(path, ROOT))
    return out


def literal_table_name(name, path):
    try:
        with open(os.path.join(ROOT, path), encoding='utf-8') as source:
            text = source.read()
    except (OSError, UnicodeDecodeError):
        return None
    declaration = re.search(
        r'func\s+\(\s*(?:\w+\s+)?\*?' + re.escape(name)
        + r'\s*\)\s*TableName\s*\(\s*\)\s+string\s*\{\s*return\s+"([^"]+)"\s*\}',
        text,
    )
    return declaration.group(1) if declaration else None


def has_registered_table_owner(name, models, registered):
    owner = MODEL_TABLE_VIEWS.get(name)
    if owner not in registered or owner not in models:
        return False
    table = literal_table_name(name, models[name])
    return table is not None and table == literal_table_name(owner, models[owner])


def _names_in(text):
    out = set(m.group(2) for m in REGISTERED_QUALIFIED.finditer(text))
    out |= set(m.group(1) for m in REGISTERED_BARE.finditer(text))
    for m in re.finditer(r'RegisterExtraModels?\(\s*&(\w+)\.(\w+)\{\}', text):
        out.add(m.group(2))
    for m in re.finditer(r'RegisterExtraModels?\(\s*&(\w+)\{\}', text):
        out.add(m.group(1))
    return out


def collect_registered():
    names = set()
    if os.path.isfile(MIGRATE):
        with open(MIGRATE, encoding='utf-8') as source:
            names |= _names_in(source.read())

    mig_dir = os.path.join(USER_SERVER, 'internal', 'migration', 'migrations')
    if os.path.isdir(mig_dir):
        for fn in sorted(os.listdir(mig_dir)):
            if fn.endswith('.go'):
                with open(os.path.join(mig_dir, fn), encoding='utf-8') as source:
                    names |= _names_in(source.read())

    for path in iter_go_files(USER_SERVER):
        if path.endswith('_test.go'):
            continue
        try:
            with open(path, encoding='utf-8') as source:
                text = source.read()
        except (OSError, UnicodeDecodeError):
            continue
        if 'RegisterExtraModels' in text:
            names |= _names_in(text)
    return names


def main():
    if not os.path.isfile(MIGRATE):
        print("❌ 找不到 %s" % MIGRATE)
        return 2

    models = collect_models()
    registered = collect_registered()
    missing = {k: v for k, v in models.items()
               if k not in registered and k not in ALLOWLIST
               and not has_registered_table_owner(k, models, registered)}

    print("GORM 模型候选：%d    已注册 AutoMigrate：%d" % (len(models), len(registered)))

    if '--all' in sys.argv:
        print("\n已注册（前 10 个示例）：")
        for n in sorted(registered & set(models))[:10]:
            print("   ✅ %s" % n)
        print("   ... 共 %d 个" % len(registered & set(models)))

    if not missing:
        print("✅ 所有带 gorm tag / TableName 的模型均已注册 AutoMigrate")
        return 0

    print("\n❌ 以下 %d 个模型**未注册** AutoMigrate（全新部署不会建表）：" % len(missing))
    for name in sorted(missing):
        print("   %-28s %s" % (name, missing[name]))

    if ALLOWLIST:
        print("\n（已忽略 allowlist：%s）" % '、'.join(sorted(ALLOWLIST)))

    print("\n处理：")
    print("  ① 确属遗漏 → 加进 internal/pkg/db/migrate.go 的 allModels()")
    print("  ② 确属非表（视图/DTO/只读映射）→ 加进本脚本 ALLOWLIST 并注明理由")
    return 1


if __name__ == '__main__':
    sys.exit(main())
