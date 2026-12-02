#!/usr/bin/env python3
import argparse
import json
import re
import sys
from collections import Counter, defaultdict
from pathlib import Path

SCRIPT_DIR = Path(__file__).resolve().parent
WORKSPACE_ROOT = SCRIPT_DIR.parent.parent
DEFAULT_INPUT = WORKSPACE_ROOT / "E_commerce_Customer_Service/test_clean_v2.jsonl"
DEFAULT_OUTPUT = SCRIPT_DIR / "faq_seed.json"
DEFAULT_TOP_N = 50

SIMHASH_BITS = 32
SIMHASH_HAMMING_THRESHOLD = 3


def classify_intent(question: str) -> str:
    q = question.lower()
    if any(k in q for k in ["邮", "快递", "发货", "韵达", "邮政", "顺丰", "ems", "中通", "圆通", "申通", "物流", "到货"]):
        return "logistics"
    if any(k in q for k in ["价格", "多少钱", "优惠", "折扣", "便宜", "贵", "价"]):
        return "pricing"
    if any(k in q for k in ["退", "换", "退款", "退货", "换货", "售后"]):
        return "aftersales"
    if any(k in q for k in ["尺码", "尺寸", "颜色", "规格", "材质", "质量", "好不好", "怎么样"]):
        return "product"
    if any(k in q for k in ["活动", "促销", "买", "下单", "订单", "支付"]):
        return "order"
    return "general"


def normalize_text(s: str) -> str:
    return re.sub(r"\s+", "", s).strip().lower()




def _fnv1a_64(token: str) -> int:
    h = 0xcbf29ce484222325
    for ch in token:
        h ^= ord(ch)
        h = (h * 0x100000001b3) & 0xFFFFFFFFFFFFFFFF
    return h


def _tokenize_for_simhash(text: str) -> list:
    text = normalize_text(text)
    if not text:
        return []
    tokens = []
    for ch in text:
        if _is_cjk(ch):
            tokens.append(ch)
    for i in range(len(text) - 1):
        if _is_cjk(text[i]) and _is_cjk(text[i + 1]):
            tokens.append(text[i:i + 2])
    for w in re.split(r"[^a-z0-9]+", text):
        if len(w) >= 2:
            tokens.append(w)
    return tokens


def _is_cjk(ch: str) -> bool:
    return "\u4e00" <= ch <= "\u9fff"


def simhash64(text: str) -> int:
    tokens = _tokenize_for_simhash(text)
    if not tokens:
        return 0
    v = [0] * SIMHASH_BITS
    for tok in tokens:
        h = _fnv1a_64(tok)
        for i in range(SIMHASH_BITS):
            if (h >> i) & 1:
                v[i] += 1
            else:
                v[i] -= 1
    fingerprint = 0
    for i in range(SIMHASH_BITS):
        if v[i] > 0:
            fingerprint |= 1 << i
    return fingerprint


def hamming_distance(a: int, b: int) -> int:
    x = a ^ b
    cnt = 0
    while x:
        cnt += x & 1
        x >>= 1
    return cnt


def _jaccard(a_tokens: list, b_tokens: list) -> float:
    if not a_tokens or not b_tokens:
        return 0.0
    sa, sb = set(a_tokens), set(b_tokens)
    inter = len(sa & sb)
    union = len(sa | sb)
    return inter / union if union else 0.0


def dedup_by_simhash(entries: list, threshold: int = SIMHASH_HAMMING_THRESHOLD) -> list:
    if not entries:
        return []
    sorted_entries = sorted(entries, key=lambda e: (-int(e.get("hit_count", 0)), e.get("question", "")))
    token_cache: dict = {}
    def _toks(q: str) -> list:
        if q not in token_cache:
            token_cache[q] = _tokenize_for_simhash(q)
        return token_cache[q]
    kept: list = []
    kept_fps: list = []
    kept_toks: list = []
    for e in sorted_entries:
        q = e.get("question", "")
        fp = simhash64(q)
        toks = _toks(q)
        is_dup = False
        for kept_fp, kept_tok in zip(kept_fps, kept_toks):
            if hamming_distance(fp, kept_fp) <= threshold:
                is_dup = True
                break
            if _jaccard(toks, kept_tok) >= 0.7:
                is_dup = True
                break
        if not is_dup:
            kept.append(e)
            kept_fps.append(fp)
            kept_toks.append(toks)
    return kept


def extract_pairs(input_path: Path, top_n: int) -> list[dict]:
    if not input_path.exists():
        raise FileNotFoundError(f"输入文件不存在: {input_path}")

    pair_counter: Counter = Counter()
    answer_pool: defaultdict = defaultdict(list)
    seen_normalized: set = set()

    with input_path.open(encoding="utf-8") as f:
        for line_num, line in enumerate(f, 1):
            try:
                item = json.loads(line)
            except json.JSONDecodeError:
                continue
            messages = item.get("messages", [])
            user_q = None
            assistant_a = None
            for m in messages:
                if m.get("role") == "user" and user_q is None:
                    user_q = m.get("content", "").strip()
                elif m.get("role") == "assistant":
                    assistant_a = m.get("content", "").strip()
            if not user_q or not assistant_a:
                continue
            if len(user_q) < 3 or len(user_q) > 200:
                continue
            if len(assistant_a) < 1 or len(assistant_a) > 500:
                continue
            key = normalize_text(user_q)
            if key in seen_normalized:
                continue
            seen_normalized.add(key)
            pair_counter[(user_q, assistant_a)] += 1
            answer_pool[user_q].append(assistant_a)

    top = pair_counter.most_common(top_n)
    candidates = []
    for (q, a), count in top:
        keywords = []
        chars = re.findall(r"[\u4e00-\u9fff]+", q)
        for word in chars:
            for i in range(len(word) - 1):
                kw = word[i:i + 2]
                if kw not in keywords:
                    keywords.append(kw)
        keywords = keywords[:5]
        candidates.append({
            "question": q,
            "answer": a,
            "hit_count": count,
            "intent": classify_intent(q),
            "category": classify_intent(q),
            "keywords": keywords,
            "confidence": 0.85,
            "enabled": True,
        })

    out = dedup_by_simhash(candidates, SIMHASH_HAMMING_THRESHOLD)
    return out


def main() -> int:
    parser = argparse.ArgumentParser(description="从电商客服数据集提取 FAQ 种子")
    parser.add_argument("--input", type=Path, default=DEFAULT_INPUT, help="输入 JSONL 路径")
    parser.add_argument("--output", type=Path, default=DEFAULT_OUTPUT, help="输出 JSON 路径")
    parser.add_argument("--top", type=int, default=DEFAULT_TOP_N, help="Top N 高频问答")
    args = parser.parse_args()

    try:
        entries = extract_pairs(args.input, args.top)
    except FileNotFoundError as e:
        print(f"[ERROR] {e}", file=sys.stderr)
        return 1

    args.output.parent.mkdir(parents=True, exist_ok=True)
    args.output.write_text(json.dumps(entries, ensure_ascii=False, indent=2), encoding="utf-8")

    by_intent = Counter(e["intent"] for e in entries)
    print(f"[OK] 已提取 {len(entries)} 条 FAQ 种子 (含 simhash 去重)")
    print(f"[OK] 输出文件: {args.output}")
    print(f"[INFO] 分类分布: {dict(by_intent)}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
