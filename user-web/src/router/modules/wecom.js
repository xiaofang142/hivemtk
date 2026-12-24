export default [
  {
    path: '/wecom',
    name: 'WeComLegacy',
    redirect: '/channels/accounts',
    meta: { title: '渠道账号', group: 'channel', icon: 'ChatDotRound', requiresAuth: true, requiresAdmin: true }
  },
  {
    path: '/wecom/application',
    name: 'WeComApplicationLegacy',
    redirect: '/channels/accounts',
    meta: { title: '渠道账号', group: 'channel', icon: 'ChatDotRound', requiresAuth: true, requiresAdmin: true }
  }
]
