export const channels = [
  { id: 'web_embed', label: '网页客服' },
  { id: 'tiktok', label: 'TikTok' },
  { id: 'wechat', label: '微信公众号' },
  { id: 'wecom', label: '企业微信' },
  { id: 'wecomcs', label: '微信客服' },
  { id: 'wecombot', label: '企微机器人', mark: 'wecom' },
  { id: 'telegram', label: 'Telegram' },
  { id: 'whatsapp', label: 'WhatsApp' },
  { id: 'feishu', label: '飞书' },
  { id: 'dingtalk', label: '钉钉' },
  { id: 'slack', label: 'Slack' },
  { id: 'onebot', label: 'OneBot' },
  { id: 'custom', label: '自定义渠道' },
  { id: 'shopee', label: 'Shopee', experimental: true },
  { id: 'walmart_us', label: 'Walmart', experimental: true },
]

export const notificationRoutes = [
  { id: 'in_app', label: '站内通知' },
  ...channels.filter(channel => ['wecom', 'telegram', 'feishu'].includes(channel.id)),
]

export const chapters = [
  { id: 'report', start: 0, label: '上报消息' },
  { id: 'bus', start: 3, label: '消息总线' },
  { id: 'agents', start: 6, label: '智能体处理' },
  { id: 'deliver', start: 9, label: '回复与提醒' },
  { id: 'notified', start: 12, label: '通知完成' },
]

export const journeyDuration = 15

export function journeyAt(seconds) {
  const chapter = chapters.findLast(step => seconds >= step.start).id
  const completed = []
  if (seconds >= 9) completed.push('reply', 'profile')
  if (seconds >= 12) completed.push('lead')
  return { chapter, completed }
}
