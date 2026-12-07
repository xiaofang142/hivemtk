import { http } from '@/utils/request'

// 消息旅程监测（任务四）：接入 → 总线 → 自动回复 → 线索总结 → 通知。
// 只读；分母与状态判定都在后端 service，前端不做二次聚合。
export function getMessageJourney(params = {}) {
  return http.get('/api/message-journey', { params })
}

export default { getMessageJourney }
