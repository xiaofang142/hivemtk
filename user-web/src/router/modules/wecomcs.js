export default [
  {
    path: '/wecomcs',
    name: 'WeComCSLegacy',
    redirect: '/channels/accounts',
    meta: { title: '渠道账号', group: 'channel', icon: 'ChatDotRound', requiresAuth: true, requiresAdmin: true }
  },
  {
    path: '/wecomcs/account',
    name: 'WeComCSAccountLegacy',
    redirect: '/channels/accounts',
    meta: { title: '渠道账号', group: 'channel', icon: 'ChatDotRound', requiresAuth: true, requiresAdmin: true }
  }
]
