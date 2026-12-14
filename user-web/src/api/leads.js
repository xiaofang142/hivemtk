import { http } from '@/utils/request'

const base = '/api/manage/leads'

// US2 线索模块接口（后端 T044：通知路由 / 判定证据 / 归档 / 权限内列表）。
export const leadsApi = {
  // 发掘规则（关键词/语义关键词/规则描述）随「线索发现智能体」读写，
  // 旧 /api/manage/leads/rules 已下线，不再保留第二套规则入口。
  listNotifyRoutes(params = {}) {
    return http.get(`${base}/notify-routes`, params)
  },
  listNotifySenders(channel) {
    return http.get(`${base}/notify-senders`, { channel })
  },
  createNotifyRoute(data) {
    return http.post(`${base}/notify-routes`, data)
  },
  deleteNotifyRoute(routeId) {
    return http.delete(`${base}/notify-routes/${routeId}`)
  },
  listScopedMessages(params = {}) {
    return http.get(`${base}/messages`, params)
  },
  listScopedCustomers(params = {}) {
    return http.get(`${base}/customers`, params)
  },
  judgementHits(judgementId) {
    return http.get(`${base}/judgements/${judgementId}/hits`)
  },
  archiveClue(data) {
    return http.post(`${base}/archive`, data)
  }
}

export default leadsApi
