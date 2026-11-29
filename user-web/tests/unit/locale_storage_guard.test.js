import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

// F-S119-01 回归：第三方 iframe / 隐私模式下浏览器会拒绝 localStorage，
// 且 i18n 在**模块求值阶段**就读取语言。这里必须保证 import 本身不抛错，
// 否则 App 与 chat/embed 独立包都会白屏（不是降级，是完全不挂载）。

const denied = () => {
  throw new DOMException('The operation is insecure.', 'SecurityError');
};

beforeEach(() => {
  vi.resetModules();
});

afterEach(() => {
  vi.restoreAllMocks();
  document.documentElement.removeAttribute('dir');
  document.documentElement.removeAttribute('lang');
});

describe('存储被禁用时的 i18n 启动', () => {
  it('getItem/setItem 抛 SecurityError 时仍能 import 并正常翻译', async () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(denied);
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(denied);

    const { default: i18n } = await import('../../src/i18n/index.js');
    const locale = i18n.global.locale.value;
    expect([...i18n.global.availableLocales]).toContain(locale);

    const text = i18n.global.t('menu.faqKb');
    expect(typeof text).toBe('string');
    expect(text).not.toBe('menu.faqKb');
    expect(text.length).toBeGreaterThan(0);
  });

  it('localStorage 访问器本身抛错（sandbox iframe）时 import 不抛错', async () => {
    vi.spyOn(window, 'localStorage', 'get').mockImplementation(denied);

    const { default: i18n } = await import('../../src/i18n/index.js');
    expect(typeof i18n.global.t('menu.faqKb')).toBe('string');
  });

  it('写入失败时 setLocale/getStoredLocale 通过内存副本保持自洽', async () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(denied);
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(denied);

    const { getStoredLocale, setLocale } = await import('../../src/i18n/locale.js');
    expect(() => setLocale('ar')).not.toThrow();
    expect(getStoredLocale()).toBe('ar');
    expect(document.documentElement.getAttribute('dir')).toBe('rtl');
    expect(document.documentElement.getAttribute('lang')).toBe('ar');
  });
});
