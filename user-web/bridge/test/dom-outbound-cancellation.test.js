import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import * as dom from '../src/core/dom.js';

beforeEach(() => {
  vi.useFakeTimers();
  document.body.innerHTML = '<textarea></textarea><button>send</button>';
  vi.spyOn(globalThis, 'MouseEvent').mockImplementation(function(type, options) {
    return new Event(type, options);
  });
});

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

describe('出站 DOM 不可逆动作', () => {
  it('增强点击只产生一次 click', () => {
    const button = document.querySelector('button');
    const click = vi.fn();
    button.addEventListener('click', click);
    dom.enhancedClick(button);
    expect(click).toHaveBeenCalledTimes(1);
  });

  it('点击抛错后不补第二次 click', () => {
    const button = document.querySelector('button');
    const dispatched = vi.spyOn(button, 'dispatchEvent');
    vi.spyOn(button, 'click').mockImplementation(() => { throw new Error('unknown click'); });
    expect(() => dom.enhancedClick(button)).toThrow('unknown click');
    expect(dispatched).not.toHaveBeenCalled();
  });

  it.each([
    () => { throw new Error('identity unavailable'); },
    () => undefined,
  ])('身份检查没有明确通过时拒绝发送', (assertConv) => {
    const input = document.querySelector('textarea');
    input.value = 'draft';
    expect(() => dom.assertConvOrAbort(input, assertConv)).toThrow('conv-drift');
    expect(input.value).toBe('');
  });
});

describe('出站输入取消', () => {
  it.each(['humanType', 'simulateTyping', 'fillContentEditableHumanized'])('%s 在取消后停止写入并清理定时器', async (name) => {
    const input = document.querySelector('textarea');
    const controller = new AbortController();
    const typing = dom[name](input, 'A😀中文XYZ', { interval: 100, signal: controller.signal });
    const outcome = typing.catch(error => error);
    controller.abort();
    const stopped = input.value;
    await vi.runAllTimersAsync();
    expect((await outcome)?.name).toBe('AbortError');
    expect(input.value).toBe(stopped);
    expect(vi.getTimerCount()).toBe(0);
  });

  it.each(['humanType', 'simulateTyping'])('%s 按完整码点输入 emoji', async (name) => {
    const chunks = [];
    const input = document.querySelector('textarea');
    document.execCommand = vi.fn((_action, _show, value) => { chunks.push(value); return true; });
    input.addEventListener('input', () => { chunks.push(input.value); });
    const typing = dom[name](input, '😀B', { interval: 100 });
    await vi.runAllTimersAsync();
    await typing;
    expect(chunks[0]).toBe('😀');
    expect(chunks.some(chunk => /[\ud800-\udbff](?![\udc00-\udfff])|(?<![\ud800-\udbff])[\udc00-\udfff]/u.test(chunk))).toBe(false);
  });

  it('等待元素可立即取消且不会残留轮询', async () => {
    const controller = new AbortController();
    const pending = dom.waitFor('.missing', { signal: controller.signal }).catch(error => error);
    controller.abort();
    await vi.advanceTimersByTimeAsync(8200);
    expect((await pending)?.name).toBe('AbortError');
    expect(vi.getTimerCount()).toBe(0);
  });
});
