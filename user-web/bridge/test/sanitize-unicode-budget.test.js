import { describe, expect, it } from 'vitest';
import { sanitizeForDisplay } from '../src/core/sanitize.js';

describe('出站 UTF-8 预算', () => {
  it.each([
    ['中文内容', 5, '中'],
    ['A😀B', 4, 'A'],
    ['A😀B', 5, 'A😀'],
    ['𠀀𠀁', 7, '𠀀'],
    ['é中😀Z', 9, 'é中😀'],
    ['abc', 0, ''],
    ['abc', -1, ''],
    ['abc', 1.9, 'a'],
  ])('将 %s 限制在 %s 字节且保留完整码点', (input, budget, expected) => {
    const result = sanitizeForDisplay(input, budget);
    expect(result).toBe(expected);
    expect(Buffer.byteLength(result, 'utf8')).toBeLessThanOrEqual(Math.max(0, Math.floor(budget)));
  });

  it('默认中文输出不超过四 KiB', () => {
    const result = sanitizeForDisplay('中'.repeat(4096));
    expect(result).toBe('中'.repeat(1365));
    expect(Buffer.byteLength(result, 'utf8')).toBe(4095);
  });

  it('将孤立代理码元规范为完整替换字符', () => {
    expect(sanitizeForDisplay('A\ud83dB', 4)).toBe('A\ufffd');
    expect(sanitizeForDisplay('\udc00', 2)).toBe('');
  });

  it('先移除控制字符再计算预算', () => {
    expect(sanitizeForDisplay('\u0000中\u0001😀', 7)).toBe('中😀');
  });
});
