import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { makeSendMediaHook, fetchMediaFile, waitForMediaInEditor } from '../src/core/media-inject.js';
import { createFollowUserHook } from '../src/core/follow-action.js';
import { BaseAdapter } from '../src/core/channel-adapter.js';

const log = { info() {}, warn() {}, error() {} };
let editor;
let button;
let clicks;
let permit;
let controller;

beforeEach(() => {
  vi.useFakeTimers();
  editor = document.createElement('div');
  button = document.createElement('button');
  button.textContent = '关注';
  Object.defineProperty(button, 'offsetParent', { value: document.body });
  document.body.replaceChildren(editor, button);
  clicks = vi.fn();
  permit = vi.fn(async () => {});
  controller = new AbortController();
});
afterEach(() => { vi.clearAllTimers(); vi.useRealTimers(); vi.unstubAllGlobals(); });

const options = () => ({ signal: controller.signal, assertConv: () => true, beforeCommit: permit });
const media = patch => makeSendMediaHook({ channelKey: 'test', channelLabel: 'test', findInput: () => editor,
  findSend: () => button, log, clickFn: clicks, fetchFile: async () => ({ file: new File(['x'], 'x.png') }),
  injectToEditor: async () => ({ ok: true }), clearEditor: () => {}, ...patch });

describe('媒体提交栅栏', () => {
  it('点击前等待许可且复核身份', async () => {
    let grant;
    permit.mockImplementation(() => new Promise(resolve => { grant = resolve; }));
    const pending = media()('image', 'https://example.invalid/i.png', 'c', options());
    await vi.advanceTimersByTimeAsync(500);
    expect(permit).toHaveBeenCalledTimes(1);
    expect(clicks).not.toHaveBeenCalled();
    grant();
    expect((await pending).ok).toBe(true);
    expect(clicks).toHaveBeenCalledTimes(1);
  });

  it('许可拒绝不点击', async () => {
    permit.mockRejectedValue(new Error('denied'));
    const pending = media()('image', 'https://example.invalid/i.png', 'c', options()).catch(error => error);
    await vi.runAllTimersAsync();
    expect(await pending).toBeInstanceOf(Error);
    expect(clicks).not.toHaveBeenCalled();
  });

  it('下载等待期间取消，迟到结果不再注入', async () => {
    let finish;
    const injectToEditor = vi.fn(async () => ({ ok: true }));
    const pending = media({ fetchFile: () => new Promise(resolve => { finish = resolve; }), injectToEditor })('image', 'https://example.invalid/i.png', 'c', options()).catch(error => error);
    controller.abort();
    finish({ file: new File(['x'], 'x.png') });
    await vi.runAllTimersAsync();
    expect(await pending).toMatchObject({ name: 'AbortError' });
    expect(injectToEditor).not.toHaveBeenCalled();
    expect(clicks).not.toHaveBeenCalled();
  });

  it('直接下载中止后不再走代理', async () => {
    const fetchFn = vi.fn((_url, { signal }) => new Promise((_resolve, reject) => signal.addEventListener('abort', () => reject(new DOMException('cancelled', 'AbortError')))));
    const runtime = { sendMessage: vi.fn() };
    const pending = fetchMediaFile('https://example.invalid/i.png', { fetchFn, runtime, signal: controller.signal }).catch(error => error);
    controller.abort();
    await vi.runAllTimersAsync();
    expect((await pending).name).toBe('AbortError');
    expect(runtime.sendMessage).not.toHaveBeenCalled();
  });

  it('校验等待中止会清理定时器', async () => {
    const pending = waitForMediaInEditor(editor, { signal: controller.signal }).catch(error => error);
    controller.abort();
    await vi.runAllTimersAsync();
    expect((await pending).name).toBe('AbortError');
  });
});

describe('关注提交栅栏', () => {
  const follow = patch => createFollowUserHook({ channelKey: 'test', channelLabel: 'test', findCandidates: () => [button],
    clickFn: clicks, delayFn: async () => {}, log, ...patch });

  it('关注点击前申请一次许可', async () => {
    await follow()(options());
    expect(permit).toHaveBeenCalledTimes(1);
    expect(clicks).toHaveBeenCalledTimes(1);
    expect(permit.mock.invocationCallOrder[0]).toBeLessThan(clicks.mock.invocationCallOrder[0]);
  });

  it('已关注跳过也取得当前租约许可后再按已交付确认', async () => {
    button.textContent = '已关注';
    await expect(follow()(options())).resolves.toMatchObject({ ok: true, skipped: 'already_followed' });
    expect(permit).toHaveBeenCalledTimes(1);
    expect(clicks).not.toHaveBeenCalled();
  });

  it('许可等待中身份漂移或按钮成为已关注态时不点击', async () => {
    permit.mockImplementation(async () => { button.textContent = '已关注'; });
    await follow()(options());
    expect(clicks).not.toHaveBeenCalled();
  });

  it('延迟期间取消不能继续申请许可或点击', async () => {
    let done;
    const pending = follow({ delayFn: () => new Promise(resolve => { done = resolve; }) })(options()).catch(error => error);
    controller.abort();
    done();
    await pending;
    expect(permit).not.toHaveBeenCalled();
    expect(clicks).not.toHaveBeenCalled();
  });

  it('adapter贯穿账号、会话与单次许可', async () => {
    let account = 'a';
    const adapter = new BaseAdapter({ channel: 'test', hooks: { getAccountId: () => account, getConversationId: () => 'c',
      followUser: follow() }, rateLimiter: { cfg: { minIntervalMs: 0 }, tryAcquire: () => ({ allowed: true }), markSent() {} } });
    adapter.setFollowUserEnabled(true, ['test']);
    permit.mockImplementation(async () => { account = 'other'; });
    await adapter.followUser({ conversationId: 'c', accountId: 'a', ...options() });
    expect(permit).toHaveBeenCalledTimes(1);
    expect(clicks).not.toHaveBeenCalled();
  });
});
