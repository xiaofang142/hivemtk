import { describe, it, expect, beforeEach, vi } from 'vitest';
import { buildDouyinAdapter } from '../src/channels/douyin.js';
import { buildXhsAdapter } from '../src/channels/xhs.js';

// 真机取证（2026-12-07）：
//   抖音群聊「Hivemtk(3)」——标题不含任何群关键字，群主普通消息也没有 @ 前缀，
//   旧实现靠标题关键字 + 文本结构必然漏判为单聊。可靠判据是消息内存在
//   MessageBoxMessageTitletitleWrapper（发送者昵称行），单聊没有。
//   小红书群聊「xapptool的群聊」——群图标走 msg-img.xhscdn.com/im-avatar/，
//   单聊头像走 sns-avatar-qc.xhscdn.com/avatar/。用资源域判据替代群名关键字。

function visible() {
  Object.defineProperty(HTMLElement.prototype, 'offsetParent', {
    configurable: true,
    get() { return this.parentElement ? {} : null; },
  });
}

function locationFor(host, pathname) {
  vi.stubGlobal('location', { href: `https://${host}${pathname}`, pathname, search: '', hostname: host });
}

describe('抖音群聊识别：标题不含群关键字也要判对', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    visible();
  });

  it('存在发送者昵称行的消息被识别为群聊', () => {
    locationFor('www.douyin.com', '/chat');
    document.body.innerHTML = `
      <div class="messageMessageListlist">
        <div class="messageMessageBoxmessageBox">
          <div class="MessageBoxMessageTitletitleWrapper">
            <span class="MessageBoxMessageTitleavatarName">做点吃的也不是很难啊</span>
            <span class="MessageBoxMessageTitleroleTag">群主</span>
          </div>
          <div class="MessageBoxContentcolumnBox">
            <div class="MessageBoxContentrowBox" style="display:flex;flex-direction:row">
              <div class="MessageItemTextcontainer"><p>大家好</p></div>
            </div>
          </div>
        </div>
      </div>`;
    const adapter = buildDouyinAdapter();
    const item = document.querySelector('.MessageItemTextcontainer');
    const parsed = adapter.hooks.parseMessageItem(item);
    expect(parsed.is_group).toBe(true);
  });

  it('无昵称行的单聊消息不被误判为群聊', () => {
    locationFor('www.douyin.com', '/chat');
    document.body.innerHTML = `
      <div class="messageMessageListlist">
        <div class="messageMessageBoxmessageBox">
          <div class="MessageBoxContentcolumnBox">
            <div class="MessageBoxContentrowBox" style="display:flex;flex-direction:row">
              <div class="MessageItemTextcontainer"><p>在吗</p></div>
            </div>
          </div>
        </div>
      </div>`;
    const adapter = buildDouyinAdapter();
    const item = document.querySelector('.MessageItemTextcontainer');
    const parsed = adapter.hooks.parseMessageItem(item);
    expect(parsed.is_group).toBe(false);
  });

  it('群聊里自己的消息同样带昵称行，昵称不能当作方向证据', () => {
    locationFor('www.douyin.com', '/chat');
    // 真机结构（2026-12-07）：自己的群消息 = 昵称行(HiveMtk) + isFromMe 容器类
    // + row-reverse；群主消息 = 无昵称行 + 无 isFromMe + row。
    document.body.innerHTML = `
      <div class="messageMessageListlist">
        <div class="messageMessageBoxmessageBox messageMessageBoxisFromMe">
          <div class="MessageBoxMessageTitletitleWrapper">
            <span class="MessageBoxMessageTitleavatarName">HiveMtk</span>
          </div>
          <div class="MessageBoxContentcolumnBox MessageBoxContentisFromMe">
            <div class="MessageBoxContentrowBox" style="display:flex;flex-direction:row-reverse">
              <div class="MessageItemTextcontainer MessageItemTextisFromMe"><p>我来回答</p></div>
            </div>
          </div>
        </div>
      </div>`;
    const adapter = buildDouyinAdapter();
    const item = document.querySelector('.MessageItemTextcontainer');
    const parsed = adapter.hooks.parseMessageItem(item);
    // 关键断言：昵称行存在证明是群聊；sender_name 不因昵称等于账号名就被当作方向证据。
    // 方向本身由服务端 ResolveInboundDirection 依头像/名称裁决，前端只报事实。
    expect(parsed.is_group).toBe(true);
    expect(parsed.extra.direction_observed).toBeDefined();
  });
});

describe('小红书群聊识别：资源域判据', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    visible();
  });

  it('群图标走 /im-avatar/ 域被识别为群聊', () => {
    locationFor('www.xiaohongshu.com', '/chat/138227737625375969');
    document.body.innerHTML = `
      <div class="xhs-im-chat-window__header">
        <img class="xhs-im-chat-window__header-avatar" src="https://msg-img.xhscdn.com/im-avatar/6b1565c76907d60015c1776e.png?imageView2/2/w/120">
        <div class="xhs-im-chat-window__header-info"><span>xapptool的群聊</span></div>
      </div>
      <div class="xhs-im-msg-list">
        <div class="chat-item" data-message-id="c.1.a">
          <div class="chat-item__bubble-row chat-item__bubble-row--left">
            <div class="chat-item__bubble chat-item__bubble--other"><p class="xhs-im-bubble__text-wrapper">你好</p></div>
          </div>
        </div>
      </div>`;
    const adapter = buildXhsAdapter();
    const item = document.querySelector('.chat-item');
    const parsed = adapter.hooks.parseMessageItem(item);
    expect(parsed.is_group).toBe(true);
  });

  it('单聊头像走 /avatar/ 域不判为群聊', () => {
    locationFor('www.xiaohongshu.com', '/chat/69c62722000000003203b0fe');
    document.body.innerHTML = `
      <div class="xhs-im-chat-window__header">
        <img class="xhs-im-chat-window__header-avatar" src="https://sns-avatar-qc.xhscdn.com/avatar/645b7f4a9262aeee795c99e7.jpg">
        <div class="xhs-im-chat-window__header-info"><span>小红薯6A57048F</span></div>
      </div>
      <div class="xhs-im-msg-list">
        <div class="chat-item" data-message-id="c.2.b">
          <div class="chat-item__bubble-row chat-item__bubble-row--left">
            <div class="chat-item__bubble chat-item__bubble--other"><p class="xhs-im-bubble__text-wrapper">在吗</p></div>
          </div>
        </div>
      </div>`;
    const adapter = buildXhsAdapter();
    const item = document.querySelector('.chat-item');
    const parsed = adapter.hooks.parseMessageItem(item);
    expect(parsed.is_group).toBe(false);
  });
});

describe('会话标识：群聊行不得把相对时间拼进会话 ID', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    visible();
  });

  it('「Hivemtk 17分钟前」剥掉时间后得到稳定群名', async () => {
    locationFor('www.douyin.com', '/chat');
    // jsdom 不计算布局，innerText 不可用；真机上昵称元素带 title，用它模拟真机可读文本。
    document.body.innerHTML = `
      <div data-e2e="conversation-item" class="conversationConversationItemwrapper conversationConversationItemcurConversation">
        <img src="https://p3-aweme-im-img.byteimg.com/tos-cn-i-abc/121da277.png">
        <span class="item-header-name-eukBdz" title="Hivemtk 17分钟前">Hivemtk 17分钟前</span>
      </div>`;
    const { refreshDouyinIdentity, readDouyinPeerIdentityLoose } = await import('../src/channels/douyin-identity.js');
    refreshDouyinIdentity(document);
    const row = document.querySelector('[data-e2e="conversation-item"]');
    // 群聊无 sec_uid，走宽松口径（conv:<name>）；严格口径只接受平台 ID。
    const peer = readDouyinPeerIdentityLoose(row);
    // 真机缺陷：旧实现产出 `conv:Hivemtk 17分钟前`，随时间变化导致同一群被算成不同会话。
    expect(peer).not.toContain('分钟前');
    expect(peer).toContain('Hivemtk');
  });

  it('单聊行仍是干净的平台 ID，不受剥离规则影响', async () => {
    locationFor('www.douyin.com', '/chat');
    document.body.innerHTML = `
      <div data-e2e="conversation-item" class="conversationConversationItemcurConversation">
        <img src="https://p11.douyinpic.com/img/aweme-avatar/tos-cn-avt-0015_1f63eab5bb61351c2435a7a2285b74b8~c5_168x168.webp">
        <div>做点吃的也不是很难啊 昨天 22:08 2小时内在线</div>
      </div>`;
    const { refreshDouyinIdentity, readDouyinPeerIdentity } = await import('../src/channels/douyin-identity.js');
    refreshDouyinIdentity(document);
    const row = document.querySelector('[data-e2e="conversation-item"]');
    const peer = readDouyinPeerIdentity(row);
    expect(peer).not.toContain('昨天');
    expect(peer).not.toContain('2小时内在线');
  });
});

describe('群聊上行：sender_name / sender_avatar 必须带上发言人身份', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    visible();
  });

  it('抖音群聊取气泡上方的发送者昵称', () => {
    locationFor('www.douyin.com', '/chat');
    document.body.innerHTML = `
      <div class="messageMessageListlist">
        <div class="messageMessageBoxmessageBox">
          <div class="MessageBoxMessageTitletitleWrapper">
            <span class="MessageBoxMessageTitleavatarName">做点吃的也不是很难啊</span>
            <span class="MessageBoxMessageTitleroleTag">群主</span>
          </div>
          <div class="MessageBoxContentcolumnBox">
            <div class="MessageBoxContentrowBox" style="display:flex;flex-direction:row">
              <div class="MessageItemTextcontainer"><p>大家好</p></div>
            </div>
          </div>
          <img src="https://p26.douyinpic.com/img/aweme-avatar/tos-cn-avt-0015_1f63eab5bb61351c2435a7a2285b74b8~c5_168x168.webp">
        </div>
      </div>`;
    const adapter = buildDouyinAdapter();
    const item = document.querySelector('.MessageItemTextcontainer');
    const parsed = adapter.hooks.parseMessageItem(item);
    // 旧实现群聊恒留空：AI 与线索侧无从知道谁在说话。
    expect(parsed.is_group).toBe(true);
    expect(parsed.sender_name).toBe('做点吃的也不是很难啊');
    expect(parsed.sender_avatar).toContain('aweme-avatar');
  });

  it('小红书群聊用本条气泡头像标识发言人', () => {
    locationFor('www.xiaohongshu.com', '/chat/138227737625375969');
    document.body.innerHTML = `
      <div class="xhs-im-chat-window__header">
        <img class="xhs-im-chat-window__header-avatar" src="https://msg-img.xhscdn.com/im-avatar/6b1565c76907d60015c1776e.png">
        <div class="xhs-im-chat-window__header-info"><span>xapptool的群聊</span></div>
      </div>
      <div class="xhs-im-msg-list">
        <div class="chat-item" data-message-id="g.1.a">
          <img class="chat-item__avatar-img" src="https://sns-avatar-qc.xhscdn.com/avatar/645b7f4a9262aeee795c99e7.jpg">
          <div class="chat-item__bubble-row chat-item__bubble-row--left">
            <div class="chat-item__bubble chat-item__bubble--other"><p class="xhs-im-bubble__text-wrapper">你好</p></div>
          </div>
        </div>
      </div>`;
    const adapter = buildXhsAdapter();
    const item = document.querySelector('.chat-item');
    const parsed = adapter.hooks.parseMessageItem(item);
    // 小红书群聊不渲染成员昵称，头像就是唯一发言人身份线索。
    expect(parsed.is_group).toBe(true);
    expect(parsed.sender_avatar).toContain('645b7f4a9262aeee795c99e7');
  });
});

describe('头像与昵称必须取外层消息盒，不能被 contentBox 截胡', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    visible();
  });

  it('contentBox 带 hideAvatar 时不得取到相邻消息的头像', () => {
    locationFor('www.douyin.com', '/chat');
    // 真机结构：外层 messageMessageBoxmessageBox 内先出现带 hideAvatar 的 contentBox，
    // 真实头像与外层盒同级。旧实现 closest('[class*="messageMessageBox"]') 命中的是
    // contentBox，会把相邻消息/上一条的头像当成这条的发送者。
    document.body.innerHTML = `
      <div class="messageMessageListlist">
        <div class="messageMessageBoxmessageBox messageMessageBoxisFromMe">
          <div class="MessageBoxMessageTitletitleWrapper">
            <span class="MessageBoxMessageTitleavatarName">HiveMtk</span>
          </div>
          <img src="https://p26.douyinpic.com/img/aweme-avatar/tos-cn-i-0813c001_o03DS89H2SELF~c5.webp">
          <div class="messageMessageBoxcontentBox messageMessageBoxhideAvatar">
            <div class="MessageBoxContentcolumnBox MessageBoxContentisFromMe">
              <div class="MessageBoxContentrowBox" style="display:flex;flex-direction:row-reverse">
                <div class="MessageItemTextcontainer MessageItemTextisFromMe"><p>大家好</p></div>
              </div>
            </div>
          </div>
        </div>
      </div>`;
    const adapter = buildDouyinAdapter();
    const item = document.querySelector('.MessageItemTextcontainer');
    const parsed = adapter.hooks.parseMessageItem(item);
    expect(parsed.is_group).toBe(true);
    expect(parsed.sender_name).toBe('HiveMtk');
    // 头像必须来自外层盒（SELF），不能是 contentBox 里可能存在的干扰图
    expect(parsed.sender_avatar).toContain('o03DS89H2SELF');
  });

  it('群聊成员消息取到该成员自己的头像与该成员昵称', () => {
    locationFor('www.douyin.com', '/chat');
    document.body.innerHTML = `
      <div class="messageMessageListlist">
        <div class="messageMessageBoxmessageBox">
          <div class="MessageBoxMessageTitletitleWrapper">
            <span class="MessageBoxMessageTitleavatarName">做点吃的也不是很难啊</span>
            <span class="MessageBoxMessageTitleroleTag">群主</span>
          </div>
          <img src="https://p26.douyinpic.com/img/aweme-avatar/tos-cn-avt-0015_1f63eab5bb6135MEM~c5.webp">
          <div class="messageMessageBoxcontentBox">
            <div class="MessageBoxContentcolumnBox">
              <div class="MessageBoxContentrowBox" style="display:flex;flex-direction:row">
                <div class="MessageItemTextcontainer"><p>大家好</p></div>
              </div>
            </div>
          </div>
        </div>
      </div>`;
    const adapter = buildDouyinAdapter();
    const item = document.querySelector('.MessageItemTextcontainer');
    const parsed = adapter.hooks.parseMessageItem(item);
    expect(parsed.is_group).toBe(true);
    expect(parsed.sender_name).toBe('做点吃的也不是很难啊');
    expect(parsed.sender_avatar).toContain('1f63eab5bb6135MEM');
  });
});
