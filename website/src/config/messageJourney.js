import { demoAgents, demoInquiries } from './inboxDemo.js'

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

export const journeyInquiry = demoInquiries[1]
export const chapterDuration = 3
const agentIcon = id => demoAgents.find(agent => agent.id === id).icon

export const chapters = [
  {
    id: 'report', label: '上报消息',
    message: '从试骑时间到合适的车源，看看四个 AI 怎样配合。',
  },
  {
    id: 'reply', label: '接待咨询', name: 'AI 客服', icon: agentIcon('reply'),
    action: '解答试骑时间', result: '周六 10:00–18:00 可试骑', message: journeyInquiry.reply,
  },
  {
    id: 'profile', label: '补全画像', name: 'AI 客户', icon: agentIcon('profile'),
    action: '记录用车需求和偏好', result: '日常通勤，偏好轻便。', message: journeyInquiry.profile,
  },
  {
    id: 'lead', label: '识别意向', name: 'AI 线索', icon: agentIcon('lead'),
    action: '识别购车意向，提醒店员', result: '周六试骑 · 预算约 3,000 元', message: journeyInquiry.lead,
  },
  {
    id: 'supply', label: '供应链推荐', name: 'AI 供应链',
    icon: 'M12 2 3 7v10l9 5 9-5V7L12 2ZM3 7l9 5 9-5M12 12v10M7.5 4.5l9 5V14',
    action: '在授权范围内匹配上下游供需', result: '已推荐车源，通知账号负责人跟进',
    message: '门店想找轻便通勤车。授权范围内有上游供货商提供同类车型，建议联系核实。',
  },
  {
    id: 'notified', label: '负责人跟进',
    message: '已通知门店账号负责人跟进：向供货商确认车型和报价，再联系小周。',
  },
].map((chapter, index) => ({ ...chapter, start: index * chapterDuration }))

export const journeyAgents = chapters.filter(chapter => chapter.name)
export const journeyDuration = chapters.length * chapterDuration

export function journeyAt(seconds) {
  const chapter = chapters.findLast(step => seconds >= step.start).id
  const completed = journeyAgents.filter(agent => seconds >= agent.start + chapterDuration).map(agent => agent.id)
  return { chapter, completed }
}

export function advanceJourney(seconds, elapsed, reducedMotion) {
  const next = seconds + elapsed
  return reducedMotion ? Math.min(next, journeyDuration) : next % journeyDuration
}
