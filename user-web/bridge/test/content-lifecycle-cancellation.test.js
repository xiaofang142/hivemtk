import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const boundary = vi.hoisted(() => ({ loops: [], getCaps: vi.fn() }));
vi.mock('../src/core/polling-loop.js', () => ({
  PollingLoop: class {
    constructor() { this.cancelPendingOutbound = vi.fn(); this.stop = vi.fn(); boundary.loops.push(this); }
    start() {}
  },
  getServerCapabilities: boundary.getCaps,
}));
vi.mock('../src/core/uplink.js', () => ({ Uplink: class { enqueue() {} } }));
vi.mock('../src/core/selector-ai.js', () => ({ hydrateSelectors: vi.fn(), SELECTOR_UPDATE_MSG: 'selector-update' }));
import { startBridge } from '../src/content/common.js';

let changed;
let adapter;
let remove;

beforeEach(() => {
  vi.useFakeTimers();
  vi.clearAllMocks();
  delete window.__bridgeStarted;
  delete window.__bridgeAdapter;
  boundary.loops.length = 0;
  boundary.getCaps.mockResolvedValue({ follow_user_enabled: true, follow_user_channels: ['douyin'] });
  changed = null;
  remove = vi.fn();
  vi.stubGlobal('chrome', {
    runtime: { onMessage: { addListener: vi.fn() } },
    storage: {
      local: { get: (_key, callback) => callback({ bridgeConfig: { serverUrl: 'http://localhost' } }) },
      onChanged: { addListener: listener => { changed = listener; }, removeListener: remove },
    },
  });
  adapter = { match: () => true, getAccountId: () => 'a', start: vi.fn(), stop: vi.fn(),
    setPatrolUnreadFirstChannels: vi.fn(), setFollowUserEnabled: vi.fn() };
});
afterEach(() => {
  window.dispatchEvent(new Event('pagehide'));
  delete window.__bridgeStarted;
  delete window.__bridgeAdapter;
  vi.clearAllTimers();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('content 生命周期取消', () => {
  it('仅本地桥接身份配置变更会取消当前批次，卸载后移除监听', () => {
    startBridge('douyin', () => adapter);
    const loop = boundary.loops[0];
    changed({ other: {} }, 'local');
    changed({ bridgeConfig: {} }, 'sync');
    expect(loop.cancelPendingOutbound).not.toHaveBeenCalled();
    changed({ bridgeConfig: {} }, 'local');
    expect(loop.cancelPendingOutbound).toHaveBeenCalledTimes(1);
    window.dispatchEvent(new Event('pagehide'));
    expect(loop.stop).toHaveBeenCalled();
    expect(adapter.stop).toHaveBeenCalled();
    expect(remove).toHaveBeenCalledWith(changed);
  });

  it('卸载后迟到的能力响应不能重新开启关注', async () => {
    let resolveCaps;
    boundary.getCaps.mockImplementation(() => new Promise(resolve => { resolveCaps = resolve; }));
    startBridge('douyin', () => adapter);
    await vi.advanceTimersByTimeAsync(0);
    window.dispatchEvent(new Event('pagehide'));
    resolveCaps({ follow_user_enabled: true, follow_user_channels: ['douyin'] });
    await vi.advanceTimersByTimeAsync(0);
    expect(adapter.setFollowUserEnabled).not.toHaveBeenCalled();
  });

  it('配置变更立即关闭旧关注权限，迟到的旧响应不能重新开启', async () => {
    let resolveOld;
    boundary.getCaps.mockImplementationOnce(() => new Promise(resolve => { resolveOld = resolve; }));
    boundary.getCaps.mockResolvedValue({ follow_user_enabled: false, follow_user_channels: [] });
    startBridge('douyin', () => adapter);
    await vi.advanceTimersByTimeAsync(0);
    changed({ bridgeConfig: { newValue: { token: 'new-token' } } }, 'local');
    expect(adapter.setFollowUserEnabled).toHaveBeenLastCalledWith(false, []);
    await vi.advanceTimersByTimeAsync(0);
    resolveOld({ follow_user_enabled: true, follow_user_channels: ['douyin'] });
    await vi.advanceTimersByTimeAsync(0);
    expect(adapter.setFollowUserEnabled.mock.calls.some(([enabled]) => enabled === true)).toBe(false);
    expect(boundary.getCaps).toHaveBeenCalledTimes(2);
  });
});
