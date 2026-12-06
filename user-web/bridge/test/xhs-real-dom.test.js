import { describe, it, expect, beforeEach, vi } from 'vitest';
import { buildXhsAdapter, getConversationId, getConversationList } from '../src/channels/xhs.js';

function makeVisible(el) {
  Object.defineProperty(el, 'offsetParent', { configurable: true, get: () => ({}) });
  return el;
}

function stubLocation(path) {
  vi.stubGlobal('location', {
    href: `https://www.xiaohongshu.com${path}`,
    pathname: path,
    search: '',
    hostname: 'www.xiaohongshu.com',
    host: 'www.xiaohongshu.com',
  });
}

const REAL_DOM = `
  <div class="xhs-im-view">
    <div class="xhs-im-view__sidebar">
      <div class="xhs-im-conv-list">
        <div class="xhs-im-conv-list__scroll">
          <div class="xhs-im-conv-item xhs-im-conv-item--active" data-conv-id="63bd52380000000027029f4d" data-conv-kind="c2c">
            <div class="xhs-im-conv-item__content">
              <div class="xhs-im-conv-item__top"><span class="xhs-im-conv-item__name">雪大王</span></div>
            </div>
          </div>
          <div class="xhs-im-conv-item" data-conv-id="5e4f75e30000000001001cd8" data-conv-kind="c2c">
            <div class="xhs-im-conv-item__content">
              <div class="xhs-im-conv-item__top"><span class="xhs-im-conv-item__name">你黄黄</span></div>
            </div>
          </div>
        </div>
      </div>
    </div>
    <div class="xhs-im-view__main">
      <div class="xhs-im-chat-window">
        <div class="xhs-im-chat-window__header">
          <div class="xhs-im-chat-window__header-text"><span class="xhs-im-chat-window__header-name">雪大王</span></div>
        </div>
        <div class="xhs-im-msg-list-wrap">
          <div class="xhs-im-msg-list">
            <div class="xhs-im-msg-list__time-divider">12:14</div>
            <div class="chat-item" data-store-id="1" data-message-id="63bd52380000000027029f4d.69c730300000000034018cb2.1ea7167300ad22f" data-content-type="1">
              <div class="chat-item__content chat-item__content--left">
                <div class="chat-item__body chat-item__body--left">
                  <div class="chat-item__bubble-row chat-item__bubble-row--left">
                    <div class="chat-item__bubble chat-item__bubble--text chat-item__bubble--other">
                      <div class="xhs-im-bubble__text-wrapper"><p class="xhs-im-bubble__text">95878728570</p></div>
                    </div>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>
      <div class="xhs-im-input-bar">
        <div class="xhs-im-input-bar-editor" contenteditable="true" data-placeholder="发消息..."></div>
      </div>
    </div>
  </div>`;

describe('小红书真实 .chat-item DOM：右侧消息上报', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    vi.unstubAllGlobals();
  });

  it('左侧会话列表能枚举（data-conv-id）', () => {
    stubLocation('/chat/63bd52380000000027029f4d');
    document.body.innerHTML = REAL_DOM;
    document.querySelectorAll('.xhs-im-conv-item').forEach((el) => makeVisible(el));
    const list = getConversationList();
    expect(list.length).toBe(2);
    expect(list[0].id).toBe('63bd52380000000027029f4d');
    expect(list[0].name).toBe('雪大王');
  });

  it('当前会话 id 来自活动项 data-conv-id', () => {
    stubLocation('/chat/63bd52380000000027029f4d');
    document.body.innerHTML = REAL_DOM;
    document.querySelectorAll('.xhs-im-conv-item').forEach((el) => makeVisible(el));
    expect(getConversationId()).toBe('63bd52380000000027029f4d');
  });

  it('右侧 .chat-item 消息被捕获并上报（会话 id 正确、时间戳被过滤）', () => {
    stubLocation('/chat/63bd52380000000027029f4d');
    document.body.innerHTML = REAL_DOM;
    document.querySelectorAll('.xhs-im-conv-item, .chat-item, .xhs-im-input-bar-editor').forEach((el) => makeVisible(el));

    const adapter = buildXhsAdapter();
    const messages = [];
    adapter.start({
      onMessage: (m) => messages.push(m),
    });
    adapter._scanIncremental();

    const captured = messages;
    expect(captured.length).toBeGreaterThan(0);
    const allTexts = captured.flatMap((m) => {
      if (m.history && m.history.length) return m.history.map((h) => h.content);
      return [m.content || ''];
    });
    expect(allTexts).toContain('95878728570');      
    expect(allTexts).not.toContain('12:14');        
    // 会话 id 正确（来自活动项 data-conv-id）
    const frame = captured[0];
    const convId = frame.conversation_id;
    expect(convId).toBe('63bd52380000000027029f4d');
  });
});


describe('小红书方向：bubble-row--right/left 是真源', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    vi.unstubAllGlobals();
  });

  function item(inner) {
    document.body.innerHTML = `<div class="xhs-im-msg-list"><div class="chat-item" data-message-id="m-${Math.random()}">${inner}</div></div>`;
    return document.querySelector('.chat-item');
  }

  it('右侧气泡识别为自己发送', () => {
    const el = item('<div class="chat-item__bubble-row chat-item__bubble-row--right"><p class="xhs-im-bubble__text">hello</p></div>');
    const adapter = buildXhsAdapter();
    const msg = adapter.parseMessageItem(el, {});
    expect(msg.sender_type).toBe('self');
  });

  it('左侧气泡识别为客户', () => {
    const el = item('<div class="chat-item__bubble-row chat-item__bubble-row--left"><p class="xhs-im-bubble__text">在吗</p></div>');
    const adapter = buildXhsAdapter();
    const msg = adapter.parseMessageItem(el, {});
    expect(msg.sender_type).toBe('customer');
  });

  it('两侧都不命中时保持 unknown，不回落 customer', () => {
    const el = item('<p class="xhs-im-bubble__text">无方向标记</p>');
    const adapter = buildXhsAdapter();
    const msg = adapter.parseMessageItem(el, {});
    expect(msg.sender_type).toBe('unknown');
    expect(msg.extra.direction_observed).toBe('unknown');
  });

  it('正文叶子被选为 item 时，从祖先读到方向（真机 chat-item 嵌套）', () => {
    document.body.innerHTML = `
      <div class="xhs-im-msg-list">
        <div class="chat-item">
          <div class="chat-item__content chat-item__content--left">
            <div class="chat-item__body chat-item__body--left">
              <div class="chat-item__bubble-row chat-item__bubble-row--left">
                <div class="chat-item__bubble chat-item__bubble--text chat-item__bubble--other">
                  <div class="xhs-im-bubble__text-wrapper">
                    <p class="xhs-im-bubble__text">你在成都吗，如何联系</p>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>`;
    const leaf = document.querySelector('.xhs-im-bubble__text');
    const adapter = buildXhsAdapter();
    const msg = adapter.parseMessageItem(leaf, {});
    expect(msg.sender_type).toBe('customer');
    expect(msg.extra.direction_observed).toBe('customer');
  });

  it('祖先方向只取最近一条，不越过 chat-item 借用上一条消息的方向', () => {
    document.body.innerHTML = `
      <div class="xhs-im-msg-list">
        <div class="chat-item">
          <div class="chat-item__content chat-item__content--right">
            <div class="chat-item__bubble-row chat-item__bubble-row--right">
              <p class="xhs-im-bubble__text">我发的上一条</p>
            </div>
          </div>
        </div>
        <div class="chat-item">
          <p class="xhs-im-bubble__text">无方向标记的正文</p>
        </div>
      </div>`;
    const items = document.querySelectorAll('.xhs-im-bubble__text');
    const adapter = buildXhsAdapter();
    const msg = adapter.parseMessageItem(items[1], {});
    expect(msg.sender_type).toBe('unknown');
  });

  it('父项同时含左右气泡时保持 unknown，不任选一侧', () => {
    document.body.innerHTML = `
      <div class="xhs-im-msg-list">
        <div class="chat-item">
          <div class="chat-item__bubble-row chat-item__bubble-row--right">
            <p class="xhs-im-bubble__text">我发的</p>
          </div>
          <div class="chat-item__bubble-row chat-item__bubble-row--left">
            <p class="xhs-im-bubble__text">对方发的</p>
          </div>
        </div>
      </div>`;
    const container = document.querySelector('.chat-item');
    const adapter = buildXhsAdapter();
    const msg = adapter.parseMessageItem(container, {});
    expect(msg?.sender_type).toBe('unknown');
  });
});
