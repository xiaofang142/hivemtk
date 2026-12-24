// 2026-12-07 菜单去重：企微「多账号聚合」(/wecomAccount/list) 与
// 「系统管理 → 渠道 → 渠道账号」(/channels/accounts) 回答同一个事实
// 「有哪些企微账号」，前者只是另一套 CRUD，菜单行已从后端菜单树移除。
//
// 这里保留旧深链的重定向：老书签/历史通知里的 /wecomAccount/* 不会落进 404。
// 不要再挂 List.vue/Data.vue —— 统一事实源是 /channels/accounts，
// 企微账号表本身仍被线索通知投递使用（按 wecom_accounts 行取应用凭据）。
export default [
  {
    path: '/wecomAccount',
    name: 'WecomAccountLegacy',
    redirect: '/channels/accounts',
    meta: { title: '渠道账号', group: 'channel', requiresAuth: true }
  },
  {
    path: '/wecomAccount/list',
    name: 'WecomAccountListLegacy',
    redirect: '/channels/accounts',
    meta: { title: '渠道账号', group: 'channel', requiresAuth: true }
  },
  {
    path: '/wecomAccount/data',
    name: 'WecomAccountDataLegacy',
    redirect: '/channels/accounts',
    meta: { title: '渠道账号', group: 'channel', requiresAuth: true }
  }
]
