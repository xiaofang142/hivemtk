import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { buildDouyinAdapter } from '../src/channels/douyin.js';
import { buildXhsAdapter } from '../src/channels/xhs.js';
import { buildXianyuAdapter } from '../src/channels/xianyu.js';
import { buildTiktokAdapter } from '../src/channels/tiktok.js';
import { buildBilibiliAdapter } from '../src/channels/bilibili.js';
import { buildWeiboAdapter } from '../src/channels/weibo.js';
import { buildJdAdapter } from '../src/channels/jd.js';
import { buildPddAdapter } from '../src/channels/pdd.js';
import { buildKuaishouAdapter } from '../src/channels/kuaishou.js';
import { fillContentEditableHumanized } from '../src/core/dom.js';
import { humanDelay } from '../src/core/humanize.js';

vi.mock('../src/core/dom.js', async importOriginal => ({
  ...await importOriginal(),
  fillContentEditableHumanized: vi.fn(async () => {}),
}));
vi.mock('../src/core/humanize.js', () => ({ humanDelay: vi.fn(async () => {}) }));

const channels = [
  ['douyin', buildDouyinAdapter], ['xhs', buildXhsAdapter], ['xianyu', buildXianyuAdapter],
  ['tiktok', buildTiktokAdapter], ['bilibili', buildBilibiliAdapter], ['weibo', buildWeiboAdapter],
  ['jd', buildJdAdapter], ['pdd', buildPddAdapter], ['kuaishou', buildKuaishouAdapter],
];
let editor;
let button;
let click;
let enter;
let controller;

beforeEach(() => {
  vi.clearAllMocks();
  humanDelay.mockImplementation(async () => {});
  editor = document.createElement('div');
  editor.id = 'editor';
  editor.className = 'messageEditorinputArea editor-kit-container xhs-im-input-bar-editor';
  editor.setAttribute('contenteditable', 'true');
  editor.setAttribute('role', 'textbox');
  Object.defineProperty(editor, 'offsetParent', { value: document.body });
  button = document.createElement('button');
  button.className = 'send-btn';
  button.setAttribute('aria-label', '发送 Send');
  click = vi.fn();
  enter = vi.fn();
  button.addEventListener('click', click);
  editor.addEventListener('keydown', enter);
  document.body.replaceChildren(editor, button);
  controller = new AbortController();
});
afterEach(() => { document.body.replaceChildren(); });

describe.each(channels)('%s 文本提交边界', (channel, build) => {
  beforeEach(() => {
    if (channel === 'weibo') editor.id = 'webchat-textarea';
    Object.defineProperty(button, 'offsetParent', { value: document.body });
  });

  it('许可成功后只点击一次并贯穿键入取消上下文', async () => {
    const beforeCommit = vi.fn(async () => { expect(click).not.toHaveBeenCalled(); });
    const assertConv = () => true;
    await build().hooks.sendText('hello', { signal: controller.signal, assertConv, beforeCommit });
    expect(beforeCommit).toHaveBeenCalledTimes(1);
    expect(click).toHaveBeenCalledTimes(1);
    expect(enter).not.toHaveBeenCalled();
    expect(fillContentEditableHumanized).toHaveBeenCalledWith(editor, 'hello', expect.objectContaining({ signal: controller.signal, assertConv }));
  });

  it('许可拒绝不能点击或回车', async () => {
    const beforeCommit = vi.fn(async () => { throw new Error('denied'); });
    await expect(build().hooks.sendText('hello', { signal: controller.signal, assertConv: () => true, beforeCommit })).rejects.toThrow('denied');
    expect(click).not.toHaveBeenCalled();
    expect(enter).not.toHaveBeenCalled();
  });

  it('拟人延迟期间取消不再申请许可或提交', async () => {
    humanDelay.mockImplementation(async () => { controller.abort(); });
    const beforeCommit = vi.fn(async () => {});
    await expect(build().hooks.sendText('hello', { signal: controller.signal, assertConv: () => true, beforeCommit })).rejects.toMatchObject({ name: 'AbortError' });
    expect(beforeCommit).not.toHaveBeenCalled();
    expect(click).not.toHaveBeenCalled();
  });

  it('许可等待中会话变化不能提交', async () => {
    let current = true;
    const beforeCommit = vi.fn(async () => { current = false; });
    await expect(build().hooks.sendText('hello', { signal: controller.signal, assertConv: () => current, beforeCommit })).rejects.toMatchObject({ code: 'conv-drift' });
    expect(click).not.toHaveBeenCalled();
  });

  it('点击异常保留未知结果且不能回车重试', async () => {
    button.click = vi.fn(() => { throw new Error('click-unknown'); });
    await expect(build().hooks.sendText('hello', { signal: controller.signal, assertConv: () => true, beforeCommit: async () => {} })).rejects.toThrow('click-unknown');
    expect(button.click).toHaveBeenCalledTimes(1);
    expect(enter).not.toHaveBeenCalled();
  });
});

describe.each(channels.filter(([channel]) => channel !== 'xianyu'))('%s 关注点击边界', (_channel, build) => {
  it('点击异常不能被吞为成功或触发第二次点击', async () => {
    button.textContent = '关注';
    Object.defineProperty(button, 'offsetParent', { value: document.body });
    button.click = vi.fn(() => { throw new Error('click-unknown'); });
    const beforeCommit = vi.fn(async () => {});
    const result = await build().hooks.followUser({ signal: controller.signal, assertConv: () => true, beforeCommit });
    expect(result).toMatchObject({ ok: false, unknown: true });
    expect(beforeCommit).toHaveBeenCalledTimes(1);
    expect(button.click).toHaveBeenCalledTimes(1);
  });
});
