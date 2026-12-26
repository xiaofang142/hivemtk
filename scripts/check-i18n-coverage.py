#!/usr/bin/env python3
from __future__ import annotations

from html.parser import HTMLParser
import json
import re
import subprocess
import sys
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parent.parent
for _i, _a in enumerate(sys.argv):
    if _a == "--repo" and _i + 1 < len(sys.argv):
        REPO_ROOT = Path(sys.argv[_i + 1]).resolve()

BASELINE_REL = Path("scripts") / "i18n-coverage-baseline.json"
LOCALES_DIR = Path("user-web") / "src" / "i18n" / "locales"
WEB_ROOT = Path("user-web")
WEB_SRC = Path("user-web") / "src"
GO_I18N_DIR = Path("user-server") / "internal" / "pkg" / "i18n"
GO_MENU_REL = Path("user-server") / "internal" / "model" / "menu.go"

BASE_LOCALE = "zh"

T_CALL = re.compile(
    r"(?<![A-Za-z0-9_.])\$?t\(\s*'([^']*)'"
    r"|\bi18n(?:\.global)?\s*\.\s*\$?t\(\s*'([^']*)'"
)
DOTTED_KEY = re.compile(r"^[A-Za-z0-9_]+(?:\.[A-Za-z0-9_]+)+$")
PREFIX_KEY = re.compile(r"^[A-Za-z0-9_]+(?:\.[A-Za-z0-9_]+)*\.$")
QUOTED = re.compile(r"'([^'\n]*)'|\"([^\"\n]*)\"")
ATTR_VALUE = re.compile(r'(?::[A-Za-z_][\w.-]*|[A-Za-z_][\w.-]*)="([^"\n]*)"')
TEMPLATE_CALL = re.compile(
    r"(?:(?<![A-Za-z0-9_.])\$?t|\bi18n(?:\.global)?\s*\.\s*\$?t)\(\s*`([^`\n]*)`"
)
TEMPLATE_EXPRESSION = re.compile(r"\$\{([^{}\n]+)\}")
VUE_LOOP = re.compile(r"\s*([A-Za-z_]\w*)\s+(?:in|of)\s+([A-Za-z_]\w*)\s*")

SKIP_DIRS = {"node_modules", "dist", "coverage", ".git", ".nuxt"}
TEXT_SUFFIXES = {".vue", ".js", ".ts", ".jsx", ".tsx", ".mjs", ".cjs", ".html", ".json"}

def fail(msg: str, code: int = 2):
    print(f"❌ {msg}")
    sys.exit(code)


def leaf_keys(node, prefix: str = "") -> list[str]:
    out: list[str] = []
    if isinstance(node, dict):
        for k, v in node.items():
            out += leaf_keys(v, f"{prefix}.{k}" if prefix else str(k))
    else:
        out.append(prefix)
    return out


def locale_messages() -> dict:
    try:
        result = subprocess.run([
            "node", "--input-type=module", "-e", """
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { pathToFileURL } from 'node:url';
const root = resolve(process.argv[1], 'user-web/src/i18n');
const resources = JSON.parse(readFileSync(resolve(root, 'resources.json'), 'utf8'));
const { assembleResources } = await import(pathToFileURL(resolve(root, 'assembleResources.js')));
console.log(JSON.stringify(assembleResources(resources,
  file => JSON.parse(readFileSync(resolve(root, 'locales', file), 'utf8')))));
""", str(REPO_ROOT)], capture_output=True, text=True, check=True)
        return json.loads(result.stdout)
    except (OSError, subprocess.CalledProcessError, json.JSONDecodeError) as e:
        detail = e.stderr if isinstance(e, subprocess.CalledProcessError) else str(e)
        fail(f"语言资源装配失败: {detail}")


def backend_menu_keys() -> set[str]:
    p = REPO_ROOT / GO_MENU_REL
    if not p.is_file():
        fail(f"后端菜单注册表缺失: {p}")
    src = p.read_text(encoding="utf-8", errors="replace")
    block = re.search(r"var\s+SystemMenuTree\s*=\s*\[\]SystemMenuNode\{([\s\S]*?)\n\}", src)
    if not block:
        fail(f"{p} 里找不到 var SystemMenuTree——豁免集无法确定，本门不能空跑")
    keys = set(re.findall(r'Key:\s*"([A-Za-z0-9_]+)"', block.group(1)))
    if len(keys) < 20:
        fail(f"{p} 只解析出 {len(keys)} 个菜单 key，疑似解析失效")
    return {f"menu.{k}" for k in keys}


def validated_component_keys() -> dict[str, set[str]]:
    try:
        result = subprocess.run(
            ["node", str(REPO_ROOT / WEB_ROOT / "scripts/i18n-extract.cjs"), "--local-keys"],
            capture_output=True, text=True, check=True,
        )
        return {file: set(keys) for file, keys in json.loads(result.stdout).items()}
    except (OSError, subprocess.CalledProcessError, json.JSONDecodeError) as error:
        detail = error.stderr if isinstance(error, subprocess.CalledProcessError) else str(error)
        fail(f"组件翻译校验失败: {detail}")


def collect_t_call_keys() -> set[str]:
    base = REPO_ROOT / WEB_SRC
    if not base.is_dir():
        fail(f"前端源码目录不存在: {base}")
    out: set[str] = set()
    component_keys = validated_component_keys()
    for p in base.rglob("*"):
        if p.suffix not in (".js", ".vue", ".ts"):
            continue
        if any(seg in p.parts for seg in SKIP_DIRS):
            continue
        try:
            t = p.read_text(encoding="utf-8", errors="replace")
        except OSError:
            continue
        local_keys = component_keys.get(p.relative_to(base).as_posix(), set())
        for m in T_CALL.finditer(t):
            key = m.group(1) if m.group(1) is not None else m.group(2)
            if m.group().startswith("t(") and key in local_keys:
                continue
            if key and not (key.endswith(".") and not key.endswith("...")):
                out.add(key)
    return out


def split_javascript_items(source: str, opening: int) -> list[str] | None:
    closing_tokens = {"[": "]", "{": "}", "(": ")"}
    closing = [closing_tokens[source[opening]]]
    items: list[str] = []
    start = opening + 1
    position = start
    quote = ""
    while position < len(source):
        character = source[position]
        if quote:
            if character == "\\":
                position += 2
                continue
            if character == quote:
                quote = ""
        elif character in "'\"`":
            quote = character
        elif source.startswith("//", position):
            newline = source.find("\n", position)
            if newline < 0:
                return None
            position = newline
            continue
        elif source.startswith("/*", position):
            end = source.find("*/", position + 2)
            if end < 0:
                return None
            position = end + 2
            continue
        elif character in closing_tokens:
            closing.append(closing_tokens[character])
        elif character in "]})":
            if character != closing[-1]:
                return None
            closing.pop()
            if not closing:
                final_item = source[start:position].strip()
                if final_item:
                    items.append(final_item)
                return items
        elif character == "," and len(closing) == 1:
            items.append(source[start:position].strip())
            start = position + 1
        position += 1
    return None


class VueLoopScopes(HTMLParser):
    void_elements = {"area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "param", "source", "track", "wbr"}

    def __init__(self, source: str):
        super().__init__(convert_charrefs=False)
        self.line_offsets = [0]
        for line in source.splitlines(keepends=True):
            self.line_offsets.append(self.line_offsets[-1] + len(line))
        self.open_elements: list[tuple[str, int, str | None]] = []
        self.scopes: list[tuple[int, int, str]] = []
        self.feed(source)
        self.close()

    def source_position(self) -> int:
        line, column = self.getpos()
        return self.line_offsets[line - 1] + column

    def handle_starttag(self, tag, attrs):
        start = self.source_position()
        loop = dict(attrs).get("v-for")
        if tag in self.void_elements:
            if loop is not None:
                self.scopes.append((start, start + len(self.get_starttag_text()), loop))
        else:
            self.open_elements.append((tag, start, loop))

    def handle_startendtag(self, tag, attrs):
        loop = dict(attrs).get("v-for")
        if loop is not None:
            start = self.source_position()
            self.scopes.append((start, start + len(self.get_starttag_text()), loop))

    def handle_endtag(self, tag):
        for index in range(len(self.open_elements) - 1, -1, -1):
            opening_tag, start, loop = self.open_elements[index]
            if opening_tag != tag:
                continue
            if loop is not None:
                self.scopes.append((start, self.source_position(), loop))
            del self.open_elements[index:]
            return


def loop_template_values(source: str, expression: str, position: int,
                         scopes: list[tuple[int, int, str]]) -> set[str]:
    binding = re.fullmatch(r"([A-Za-z_]\w*)(?:\.([A-Za-z_]\w*))?", expression.strip())
    if not binding:
        return set()
    variable, property_name = binding.groups()
    for start, end, expression_source in sorted(scopes, reverse=True):
        if not start <= position < end:
            continue
        loop = VUE_LOOP.fullmatch(expression_source)
        if not loop:
            return set()
        if loop.group(1) != variable:
            continue
        declaration = re.search(r"\bconst\s+" + re.escape(loop.group(2)) + r"\s*=\s*\[", source)
        if not declaration:
            return set()
        items = split_javascript_items(source, declaration.end() - 1)
        if items is None:
            return set()
        collection_values: set[str] = set()
        for item in items:
            value_source = item
            if property_name:
                if not item.startswith("{"):
                    break
                fields = split_javascript_items(item, 0)
                if fields is None:
                    break
                selected = [field for field in fields if re.match(re.escape(property_name) + r"\s*:", field)]
                if len(selected) != 1:
                    break
                value_source = selected[0].split(":", 1)[1].strip()
            literal = QUOTED.fullmatch(value_source)
            if not literal:
                break
            collection_values.add(literal.group(1) if literal.group(1) is not None else literal.group(2))
        else:
            return collection_values
        return set()
    return set()


def template_key_references(source: str) -> set[str]:
    references: set[str] = set()
    scopes = VueLoopScopes(source).scopes
    for call in TEMPLATE_CALL.finditer(source):
        template = call.group(1)
        head = template.split("${", 1)[0]
        if "${" in template and head.endswith(".") and PREFIX_KEY.match(head):
            references.add(head)
        expanded = {""}
        previous_end = 0
        for interpolation in TEMPLATE_EXPRESSION.finditer(template):
            values = loop_template_values(source, interpolation.group(1), call.start(), scopes)
            if not values or len(expanded) * len(values) > 512:
                expanded = set()
                break
            literal = template[previous_end:interpolation.start()]
            expanded = {prefix + literal + value for prefix in expanded for value in values}
            previous_end = interpolation.end()
        suffix = template[previous_end:]
        references.update(prefix + suffix for prefix in expanded if "${" not in prefix + suffix)
    return references


def collect_literal_key_refs() -> tuple[set[str], set[str], set[str]]:
    base = REPO_ROOT / WEB_ROOT
    if not base.is_dir():
        fail(f"前端工程目录不存在: {base}")
    literals: set[str] = set()
    for p in base.rglob("*"):
        if not p.is_file() or p.suffix not in TEXT_SUFFIXES:
            continue
        if any(seg in p.parts for seg in SKIP_DIRS):
            continue
        if p.parent == REPO_ROOT / LOCALES_DIR:
            continue
        try:
            t = p.read_text(encoding="utf-8", errors="replace")
        except OSError:
            continue
        literals.update(template_key_references(t))
        for m in QUOTED.finditer(t):
            literals.add(m.group(1) if m.group(1) is not None else m.group(2))
        for attr in ATTR_VALUE.finditer(t):
            for m in QUOTED.finditer(attr.group(1)):
                literals.add(m.group(1) if m.group(1) is not None else m.group(2))
    exact = {lit for lit in literals if DOTTED_KEY.match(lit)}
    prefixes = {lit for lit in literals if PREFIX_KEY.match(lit)}
    return exact, prefixes, literals


def go_msgid_counts() -> dict[str, int]:
    base = REPO_ROOT / GO_I18N_DIR
    out: dict[str, int] = {}
    if not base.is_dir():
        return out
    for p in sorted(base.glob("*.go")):
        if p.name.endswith("_test.go"):
            continue
        try:
            t = p.read_text(encoding="utf-8", errors="replace")
        except OSError:
            continue
        out[p.name] = len(re.findall(r'^\s*(?:\w+\s*=\s*)?"[^"]{2,}"\s*:', t, re.M))
    return out


def main() -> int:
    update = "--update" in sys.argv

    t_keys = collect_t_call_keys()
    if not t_keys:
        fail("一个 t() 调用都没扫到：T_CALL 正则或路径不对。"
             "本门此刻等同于空跑，不能绿")

    dotted = {k for k in t_keys if DOTTED_KEY.match(k)}
    raw = t_keys - dotted

    messages = locale_messages()
    locales = sorted(messages)
    keys_per_locale = {lc: set(leaf_keys(messages[lc])) for lc in locales}
    base_keys = keys_per_locale[BASE_LOCALE]

    unresolvable = sorted(dotted - base_keys)
    resolved = dotted & base_keys
    resolved_ratio = round(len(resolved) * 100.0 / len(t_keys), 2) if t_keys else 0.0

    lit_exact, lit_prefixes, lit_all = collect_literal_key_refs()
    lit_exact |= {lit for lit in lit_all if lit in base_keys}
    prefix_expanded = {k for k in base_keys
                        if any(k.startswith(p) for p in lit_prefixes)}
    referenced = t_keys | backend_menu_keys() | lit_exact | prefix_expanded
    orphan_locale = sorted(base_keys - referenced)
    missing_locale = sorted(
        lc for lc in locales if lc != BASE_LOCALE and len(keys_per_locale[lc]) < len(base_keys))

    go_counts = go_msgid_counts()

    print(f"扫描面: t() 去重键 {len(t_keys)} 个 / locales {len(locales)} 种 / "
          f"{BASE_LOCALE} 词条 {len(base_keys)} 条 / 后端 i18n {len(go_counts)} 文件")
    print(f"读数: 真 i18n 键={len(dotted)}（其中解析不到词条库的={len(unresolvable)}）  "
          f"中文字面量直传={len(raw)}  词条库无人引用={len(orphan_locale)}")
    print(f"      resolved_ratio={resolved_ratio}%  go_msgid={sum(go_counts.values())}")
    print(f"      消费路径分解: t()直参命中词条={len(t_keys & base_keys)} / "
          f"后端菜单注册表={len(backend_menu_keys() & base_keys)} / "
          f"字面量整键={len(lit_exact & base_keys)} / 键前缀展开={len(prefix_expanded)}")

    if unresolvable:
        print(f"  UNRESOLVABLE: {len(unresolvable)} 个点分键在 {BASE_LOCALE}.json 里没有对应词条，"
              f"调用处等于没接 i18n。样本：{unresolvable[:5]}")
    if missing_locale:
        detail = {lc: len(keys_per_locale[lc]) for lc in missing_locale}
        print(f"  MISSING_LOCALE: 词条数少于 {BASE_LOCALE} 的语言 {detail}")

    baseline_path = REPO_ROOT / BASELINE_REL
    baseline = {}
    if baseline_path.is_file():
        try:
            baseline = json.loads(baseline_path.read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError) as e:
            fail(f"基线文件读不出来 {BASELINE_REL}: {e}")

    snapshot = {
        "_readme": "G6 i18n 棘轮基线，只许涨不许跌。刷新前先确认这次是"
                   "「补齐了词条 / 把中文直传改成点分键」而不是"
                   "「把还在用的文案删掉了」。",
        "_口径说明_2026_10_20": "本基线在 2026-10-20 重新测过一次：扫描器的"
                              "「被引用集合」此前漏认两类消费形态（i18n.global.t() "
                              "736 处调用、titleKey/roleName. 这类字面量键），"
                              "且只把点分键算作「被引用」，于是 4a60d3af 补进来的"
                              "287 条正在被消费的中文字面量键被误判成孤儿、门判红。"
                              "修正后重测：locale_orphans 1833→0（真清干净了 555 条"
                              "死词条），raw_t_calls 740→1167（不是新增，是那 736 处"
                              "i18n.global.t() 本来就在、只是从前看不见）。"
                              "本次刷新的是**测量口径**，不是放过新增。",
        "resolved_ratio": resolved_ratio,
        "t_call_keys": len(t_keys),
        "dotted_keys": len(dotted),
        "raw_t_calls": len(raw),
        "locale_orphans": len(orphan_locale),
        "base_locale_entries": len(base_keys),
    }

    if update:
        snapshot["locale_counts"] = {lc: len(v) for lc, v in keys_per_locale.items()}
        baseline_path.write_text(
            json.dumps(snapshot, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        print(f"  基线已刷新 -> {BASELINE_REL}")
        return 0

    if not baseline:
        print("  首次运行、无基线可比。跑 `python3 scripts/check-i18n-coverage.py --update` 建基线。")
        return 0

    regressions: list[str] = []
    for field, better in (("resolved_ratio", "higher"), ("raw_t_calls", "lower"),
                          ("locale_orphans", "lower")):
        want = baseline.get(field)
        got = snapshot[field]
        if want is None:
            continue
        worse = got < want if better == "higher" else got > want
        if worse:
            regressions.append(
                f"  {field} {got} 比基线 {want} 变差（方向：{better} 更好）")

    if unresolvable or missing_locale or regressions:
        for line in regressions:
            print(line)
        print("❌ i18n 门未通过：新写的文案必须先进 locales 再按点分键引；"
              "页面删了就别留词条")
        return 1
    print("✅ i18n 门通过：真 i18n 占比不低于基线，无新增中文直传与孤儿词条，各语言包齐整")
    return 0


if __name__ == "__main__":
    sys.exit(main())
