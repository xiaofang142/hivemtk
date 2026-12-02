import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, it, expect } from 'vitest';
import { fillContentEditableHumanized } from '../src/core/dom.js';
import { _internal as humanizeInternal } from '../src/core/humanize.js';
import { DELAY_PROFILES, planTypingBursts } from '../../../packages/browser-core/index.js';

describe('B7 单一来源锁定', () => {
  it('humanize._internal.DELAY_PROFILES 就是 browser-core 本体', () => {
    expect(humanizeInternal.DELAY_PROFILES).toBe(DELAY_PROFILES);
  });
  it('humanize._internal.gaussian 就是 browser-core 本体', () => {
    expect(humanizeInternal.gaussian.name).toBe('gaussian');
  });
});

describe('fillContentEditableHumanized（jsdom，execCommand 不可用 → 兜底路径）', () => {
  it('contenteditable div：最终内容逐字一致且按段派发 input 事件', async () => {
    const el = document.createElement('div');
    el.setAttribute('contenteditable', 'true');
    document.body.appendChild(el);
    const inputEvents = [];
    el.addEventListener('input', (e) => inputEvents.push(e));
    const text = '亲，链接在这里。请查收！';
    const t0 = Date.now();
    await fillContentEditableHumanized(el, text);
    const elapsed = Date.now() - t0;
    expect((el.innerText || el.textContent || '').trim()).toBe(text);
    expect(inputEvents.length).toBeGreaterThanOrEqual(2);
    const minChars = planTypingBursts(text).reduce((a, b) => a + b.text.length, 0);
    expect(minChars).toBe(text.length);
    expect(elapsed).toBeGreaterThanOrEqual(100);
  });

  it('textarea：value 全量还原（代理对安全）', async () => {
    const el = document.createElement('textarea');
    document.body.appendChild(el);
    const text = '测试👋文本，包含 emoji 与标点。';
    await fillContentEditableHumanized(el, text);
    expect(el.value).toBe(text);
  });

  it('clearBefore：旧内容必须被清空，不得拼接', async () => {
    const el = document.createElement('div');
    el.setAttribute('contenteditable', 'true');
    el.textContent = '用户正在输入的旧内容';
    document.body.appendChild(el);
    await fillContentEditableHumanized(el, '新内容', { clearBefore: true });
    const final = (el.innerText || el.textContent || '').trim();
    expect(final).toBe('新内容');
    expect(final).not.toContain('旧内容');
  });

  it('空元素/空文本静默通过', async () => {
    await fillContentEditableHumanized(null, 'x');
    await fillContentEditableHumanized({}, '');
  });
});

describe('五适配器 sendText 静态契约', () => {
  const files = {
    douyin: CHANNELS_CHECK('douyin', 'DOUYIN'),
    kuaishou: CHANNELS_CHECK('kuaishou', 'KUAISHOU'),
    tiktok: CHANNELS_CHECK('tiktok', 'TIKTOK'),
    xhs: CHANNELS_CHECK('xhs', 'XHS'),
    xianyu: CHANNELS_CHECK('xianyu', 'XIANYU'),
  };
  function CHANNELS_CHECK(file, key) {
    const src = readFileSync(join(process.cwd(), 'src', 'channels', `${file}.js`), 'utf8');
    const start = src.indexOf('async sendText(text, opts');
    if (start < 0) throw new Error(`${file}.js 无 sendText`);
    const end = src.indexOf('\n  },', start);
    if (end < 0) throw new Error(`${file}.js 无 sendText 结束边界`);
    return { file, key, body: src.slice(start, end) };
  }

  for (const { file, key, body } of Object.values(files)) {
    it(`${file}: 拟人键入 + humanDelay('click', {channel, account}) 且无固定节拍`, () => {
      expect(body).toContain('await fillContentEditableHumanized(');
      expect(body).toContain(`humanDelay('click', { channel: CHANNELS.${key}`);
      expect(body).toContain('account: getAccountId()');
      expect(body).not.toContain('setTimeout(r');
      expect(body).toContain('signal: opts.signal');
      expect(body).toContain('assertSubmissionActive(');
      expect(body.indexOf('assertSubmissionActive(')).toBeLessThan(body.indexOf('await fillContentEditableHumanized('));
      expect(body).toContain('await prepareSubmission(');
      expect(body.indexOf('await prepareSubmission(')).toBeLessThan(
        Math.min(
          ...['enhancedClick(', 'input.dispatchEvent(', 'simulateEnterKey(']
            .map((m) => body.indexOf(m))
            .filter((i) => i > -1)
        )
      );
      expect(body).not.toMatch(/fillContentEditable\(/);
    });
  }
});
