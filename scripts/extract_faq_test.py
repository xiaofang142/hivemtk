#!/usr/bin/env python3
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

import extract_faq as ef


def test_simhash_basic():
    a = ef.simhash64("韵达发货吗")
    b = ef.simhash64("韵达发货吗")
    assert a == b, f"same text should produce same simhash, got {a} vs {b}"
    print("[OK] test_simhash_basic")


def test_simhash_similar_low_distance():
    base = "韵达发货吗"
    variants = [
        "韵达发货吗",
        "韵达发货嘛",
        "韵达发货呀",
        "韵达发货呗",
        "韵达发货呢",
    ]
    base_fp = ef.simhash64(base)
    near_dup_count = 0
    for v in variants:
        d = ef.hamming_distance(base_fp, ef.simhash64(v))
        if d <= 5:
            near_dup_count += 1
    assert near_dup_count >= 4, f"expected >=4/5 variants within distance 5, got {near_dup_count}"
    print(f"[OK] test_simhash_similar_low_distance ({near_dup_count}/5 within 5-bit)")


def test_simhash_different_high_distance():
    a = ef.simhash64("韵达发货吗")
    b = ef.simhash64("退换货政策")
    d = ef.hamming_distance(a, b)
    assert d > 3, f"different topics should have hamming distance > 3, got {d}"
    print(f"[OK] test_simhash_different_high_distance (distance={d})")


def test_hamming_distance_known():
    assert ef.hamming_distance(0x0F, 0xF0) == 8
    assert ef.hamming_distance(0xFF, 0x00) == 8
    assert ef.hamming_distance(0xAB, 0xAB) == 0
    assert ef.hamming_distance(0x00, 0x01) == 1
    print("[OK] test_hamming_distance_known")


def test_dedup_5_synonym_groups():
    candidates = [
        {"question": "韵达发货吗", "hit_count": 100, "answer": "A1"},
        {"question": "韵达发货嘛", "hit_count": 95, "answer": "A1b"},
        {"question": "韵达发货么", "hit_count": 90, "answer": "A1c"},
        {"question": "顺丰到货吗", "hit_count": 80, "answer": "A2"},
        {"question": "顺丰到货嘛", "hit_count": 75, "answer": "A2b"},
        {"question": "能退款吗", "hit_count": 70, "answer": "A3"},
        {"question": "能退款嘛", "hit_count": 65, "answer": "A3b"},
        {"question": "尺码偏大吗", "hit_count": 60, "answer": "A4"},
        {"question": "尺码偏大嘛", "hit_count": 55, "answer": "A4b"},
        {"question": "有优惠吗", "hit_count": 50, "answer": "A5"},
        {"question": "有优惠嘛", "hit_count": 45, "answer": "A5b"},
        {"question": "可以换颜色吗", "hit_count": 40, "answer": "X1"},
        {"question": "支持白条吗", "hit_count": 35, "answer": "X2"},
    ]
    out = ef.dedup_by_simhash(candidates, ef.SIMHASH_HAMMING_THRESHOLD)

    assert len(out) <= 7, f"expected <= 7 entries, got {len(out)}"
    synonym_groups_kept = sum(
        1
        for e in out
        if e["question"]
        in (
            "韵达发货吗",
            "顺丰到货吗",
            "能退款吗",
            "尺码偏大吗",
            "有优惠吗",
        )
    )
    assert synonym_groups_kept == 5, f"expected 5 synonym representatives, got {synonym_groups_kept}"
    questions = [e["question"] for e in out]
    assert "韵达发货吗" in questions, "highest hit_count (韵达发货吗=100) should be kept"
    assert "顺丰到货吗" in questions, "highest hit_count (顺丰到货吗=80) should be kept"
    print(f"[OK] test_dedup_5_synonym_groups: {len(candidates)} -> {len(out)} entries")


def test_dedup_preserves_highest_hit_count():
    candidates = [
        {"question": "韵达发货吗", "hit_count": 10, "answer": "low"},
        {"question": "韵达发货嘛", "hit_count": 100, "answer": "high"},
    ]
    out = ef.dedup_by_simhash(candidates, ef.SIMHASH_HAMMING_THRESHOLD)
    assert len(out) == 1, f"expected 1 entry, got {len(out)}"
    assert out[0]["hit_count"] == 100, f"highest hit_count should be kept, got {out[0]['hit_count']}"
    print("[OK] test_dedup_preserves_highest_hit_count")


def test_dedup_empty_and_single():
    assert ef.dedup_by_simhash([]) == []
    one = [{"question": "唯一问题", "hit_count": 1, "answer": "A"}]
    out = ef.dedup_by_simhash(one)
    assert len(out) == 1
    print("[OK] test_dedup_empty_and_single")


def test_dedup_keeps_different_topics():
    candidates = [
        {"question": "可以换颜色吗", "hit_count": 10, "answer": "A"},
        {"question": "支持白条吗", "hit_count": 9, "answer": "B"},
        {"question": "有线下门店吗", "hit_count": 8, "answer": "C"},
        {"question": "支持港澳台发货吗", "hit_count": 7, "answer": "D"},
        {"question": "可以加盟吗", "hit_count": 6, "answer": "E"},
    ]
    out = ef.dedup_by_simhash(candidates, ef.SIMHASH_HAMMING_THRESHOLD)
    assert len(out) == 5, f"expected all 5 distinct topics kept, got {len(out)}"
    print(f"[OK] test_dedup_keeps_different_topics: {len(out)} entries")


def main() -> int:
    print("=" * 60)
    print("extract_faq_test.py (B-023 simhash 近似去重)")
    print("=" * 60)
    test_hamming_distance_known()
    test_simhash_basic()
    test_simhash_similar_low_distance()
    test_simhash_different_high_distance()
    test_dedup_empty_and_single()
    test_dedup_keeps_different_topics()
    test_dedup_preserves_highest_hit_count()
    test_dedup_5_synonym_groups()
    print("=" * 60)
    print("[ALL PASS] extract_faq_test.py (B-023)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
