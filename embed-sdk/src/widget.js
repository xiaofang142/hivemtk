/**
 * @file marketing-chat-widget 浮标 SDK 入口
 * @description HiveMtk 用户端 Chat Widget 嵌入 SDK(ADR-011)
 *
 * 用法(私域部署,最简集成):
 *   <script src="https://your-host/marketing-chat-widget.iife.js"></script>
 *
 * data-* 属性(与 config.js#readDataAttrs 一一对应):
 *   - data-identify-code  渠道账号识别码(cid_ 前缀),唯一身份凭证;缺失时告警,不回落默认渠道
 *   - data-api-base-url   可选,默认同源
 *   - data-position       bottom-right | bottom-left,默认 bottom-right
 *   - data-color          浮标颜色(hex),默认 #1989fa
 *   - data-title          聊天窗标题,默认 "在线客服"
 *   - data-welcome        访客打开聊天窗时的欢迎语
 *   - data-lang           zh-CN | en-US
 *   - data-visitor-id-key localStorage 中访客 UUID 的 key
 *   - data-z-index        层级,默认 9999
 *   - data-offset-x       水平边距(px),默认 24
 *   - data-offset-y       垂直边距(px),默认 24
 *   - data-width          聊天窗宽度(px),默认 380
 *   - data-height         聊天窗高度(px),默认 560
 *   - data-privacy-required="true" 开启访客隐私同意闸
 *
 * 同一组配置也可经 window.MarketingChatWidgetConfig 或 URL query(identify_code / lang)传入。
 *
 * 设计原则(2026-07-17 私域部署模式):
 *   1. 渠道身份只认 identifyCode;缺失时 console.warn,不回落默认渠道
 *   2. 浮标 + 聊天窗所有颜色 / 装饰保持极简白底
 *   3. 聊天窗走 HTTP 轮询，不建立长连接
 *   4. 断线后自动恢复：轮询按消息 id 增量拉取
 *
 * 设计原则(2026-07-21 跨域修复):
 *   1. 父端维护 allowedOrigins 白名单(自动 = [apiBaseURL, window.location.origin])
 *   2. iframe 端用具体 origin 发送 postMessage,不用 '*'
 *   3. 所有事件回调(events.onMessage 等)对外暴露,方便高级用户做埋点
 *
 * 设计原则(USR-EM-04 多实例):
 *   - 每实例独立 id,并按序号递增 z-index,避免多浮标互相遮挡
 */

import { parseConfig, normalizePrivacyNotice } from './config.js'
import { FloatingButton } from './floating-button.js'
import { IframePanel } from './iframe-panel.js'
import { ConsentGate } from './consent.js'

/**
 * @typedef {import('./config.js').McwConfig} McwConfig
 * @typedef {import('./config.js').McwEvents} McwEvents
 */

/**
 * iframe -> 父端 postMessage 消息类型
 * @typedef {Object} McwMessage
 * @property {string} type       消息类型: 'mcw-config' | 'mcw-unread' | 'mcw-ready' | 'mcw-message' | 'chat-widget-close'
 * @property {*}      [payload]  消息负载
 */

/**
 * 营销客服浮标 SDK 主类（USR-EM-04 支持多实例）
 */
class MarketingChatWidget {
  /**
   * @param {McwConfig} config
   */
  constructor(config) {
    this.id = config.id || `mcw_${Date.now()}_${Math.random().toString(36).slice(2, 8)}`
    /** @type {McwConfig} */
    this.config = config
    // specs/023：构造入口同样消毒——直接 new 不经过 parseConfig（两条接入形态行为必须一致）
    this.config.privacyNotice = normalizePrivacyNotice(this.config.privacyNotice)
    /** @type {FloatingButton|null} */
    this.button = null
    /** @type {IframePanel|null} */
    this.panel = null
    /** @type {boolean} */
    this.opened = false
    /** @type {((e: MessageEvent) => void)|null} */
    this._onWindowMessage = null
    /** @type {ConsentGate|null} 访客隐私同意闸(specs/023)；required=false 时恒 null */
    this.consentGate = null
  }

  /**
   * 初始化:创建浮标 + iframe 面板,挂载到 DOM
   * @returns {void}
   */
  init() {
    // USR-EM-04: 多实例支持：使用 z-index 隔离
    if (this.config.zIndex === undefined) {
      this.config.zIndex = 9999 + (MarketingChatWidget._instanceCount * 2)
    }
    MarketingChatWidget._instanceCount++

    this.button = new FloatingButton({
      color: this.config.color,
      position: this.config.position,
      zIndex: this.config.zIndex,
      offsetX: this.config.offsetX,
      offsetY: this.config.offsetY,
      onClick: (opened) => this.toggle(opened)
    })

    this.panel = new IframePanel({
      apiBaseURL: this.config.apiBaseURL,
      identifyCode: this.config.identifyCode,
      position: this.config.position,
      color: this.config.color,
      title: this.config.title,
      welcome: this.config.welcome,
      lang: this.config.lang,
      visitorIdKey: this.config.visitorIdKey,
      zIndex: this.config.zIndex,
      offsetX: this.config.offsetX,
      offsetY: this.config.offsetY,
      width: this.config.width,
      height: this.config.height,
      allowedOrigins: this.config.allowedOrigins,
      mode: this.config.mode,
      targetElement: this.config.targetElement,
      cspNonce: this.config.cspNonce,
      onClose: () => {
        this.opened = false
        if (this.button) this.button.setOpen(false)
        this._fireEvent('onClose')
      }
    })

    if (this.config.privacyNotice && this.config.privacyNotice.required) {
      this.consentGate = new ConsentGate({
        notice: this.config.privacyNotice,
        visitorIdKey: this.config.visitorIdKey,
        lang: this.config.lang,
        zIndex: this.config.zIndex,
        onAgree: () => {
          this.consentGate.destroy()
          if (this.opened) {
            if (this.panel) this.panel.show()
            // onOpen 语义对齐：历史行为里 open() 在窗变可见时必发 onOpen；
            // 同意闸首次开窗的"可见"发生在同意之后（2026-11-17 二次审核补——
            // 否则宿主页监听方在闸开启的部署上永远收不到 onOpen）
            this._fireEvent('onOpen')
            this._fireEvent('onPrivacyConsent', { accepted: true })
          }
        },
        onDecline: () => {
          this.consentGate.destroy()
          this._fireEvent('onPrivacyConsent', { accepted: false })
          this.close()
        }
      })
    }

    this.button.mount()

    this._bindMessageListener()

    this._fireEvent('onReady', {
      apiBaseURL: this.config.apiBaseURL,
      channelRef: this.panel.getChannelRef(),
      instanceId: this.id
    })
  }

  /**
   * 切换聊天窗开关
   * @param {boolean} opened
   * @returns {void}
   */
  toggle(opened) {
    this.opened = opened
    if (opened) {
      // specs/023：同 open() —— 未同意先弹同意层，不 show 面板
      if (this.consentGate && this.consentGate.needsConsent()) {
        this.consentGate.show()
        return
      }
      if (this.panel) this.panel.show()
      this._fireEvent('onOpen')
    } else {
      if (this.panel) this.panel.hide()
      this._fireEvent('onClose')
    }
  }

  /**
   * 打开聊天窗
   * @returns {void}
   */
  open() {
    if (this.opened) return
    this.opened = true
    if (this.button) this.button.setOpen(true)
    // specs/023：required=true 且未同意 ⇒ 只渲染同意层，不创建 iframe（= 不建访客会话、
    // 不发任何请求）；同意后由 onAgree 回调补 show()。关闭形态（缺省/required=false）
    // 走原路径，行为逐字节一致。
    if (this.consentGate && this.consentGate.needsConsent()) {
      this.consentGate.show()
      return
    }
    if (this.panel) this.panel.show()
    this._fireEvent('onOpen')
  }

  /**
   * 关闭聊天窗
   * @returns {void}
   */
  close() {
    if (!this.opened) return
    this.opened = false
    if (this.button) this.button.setOpen(false)
    if (this.panel) this.panel.hide()
    this._fireEvent('onClose')
  }

  /**
   * 设置未读角标(供宿主页面主动同步,例如接入自有消息通道时)
   * @param {number} count
   * @returns {void}
   */
  setUnread(count) {
    const n = count || 0
    if (this.button) this.button.setUnread(n)
    this._fireEvent('onUnread', { count: n })
  }

  /**
   * 完全销毁(移除浮标 + iframe + 监听器)
   * @returns {void}
   */
  destroy() {
    if (this._onWindowMessage) {
      window.removeEventListener('message', this._onWindowMessage)
      this._onWindowMessage = null
    }
    if (this.button) this.button.unmount()
    if (this.panel) this.panel.destroy()
    if (this.consentGate) this.consentGate.destroy()
    this.button = null
    this.panel = null
    this.consentGate = null
    this.opened = false
  }

  /**
   * 触发用户在 config.events 中注册的回调
   * @param {keyof McwEvents} eventName
   * @param {*} [payload]
   * @returns {void}
   * @private
   */
  _fireEvent(eventName, payload) {
    const events = (this.config && this.config.events) || {}
    const fn = events[eventName]
    if (typeof fn === 'function') {
      try {
        fn(payload)
      } catch (err) {
        console.error('[MarketingChatWidget] event ' + eventName + ' error:', err)
      }
    }
  }

  /**
   * 监听 iframe 上报的所有 postMessage 消息
   * (未读数 / onMessage 透传)
   * @returns {void}
   * @private
   */
  _bindMessageListener() {
    this._onWindowMessage = (e) => {
      // 跨域安全:仅允许白名单 origin；空白名单时回退 apiBaseURL origin（N-6②：
      // 对齐 iframe-panel.js 兜底——此前空数组可被显式传入绕过默认填充 → 全放行）
      var allowedOrigins = (this.config.allowedOrigins && this.config.allowedOrigins.length > 0)
        ? this.config.allowedOrigins
        : [(function () {
            try { return new URL(this.config.apiBaseURL).origin } catch (_) { return window.location.origin }
          }).call(this)]
      if (!allowedOrigins.includes(e.origin)) return
      const data = e.data
      if (!data || typeof data !== 'object') return

      if (data.type === 'mcw-unread') {
        this.setUnread(data.count || 0)
        return
      }

      // 透传其他消息给用户回调
      this._fireEvent('onMessage', { type: data.type, payload: data.payload })
    }
    window.addEventListener('message', this._onWindowMessage)
  }

  /**
   * 创建并自动初始化一个实例,同时挂到 window 上便于调试
   * @param {McwConfig} config
   * @returns {MarketingChatWidget}
   */
  static create(config) {
    const instance = new MarketingChatWidget(config)
    instance.init()
    if (typeof window !== 'undefined') {
      window[`mcw_${instance.id}`] = instance
    }
    return instance
  }
}

// USR-EM-04: 静态计数器（多实例 z-index 隔离）
MarketingChatWidget._instanceCount = 0

// 默认自动初始化（保留向后兼容）
const config = parseConfig()
if (config && !config._skipAutoInit) {
  const widget = new MarketingChatWidget(config)
  widget.init()

  if (typeof window !== 'undefined') {
    window.MarketingChatWidget = MarketingChatWidget
    window.mcwInstance = widget
  }
}

export default MarketingChatWidget
export { MarketingChatWidget }
