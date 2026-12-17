export default [
  {
    path: '/wecomcs',
    name: 'WeComCS',
    redirect: '/wecomcs/account',
    meta: { title: '企业微信客服', group: 'reach', icon: 'ChatDotRound', requiresAuth: true, requiresAdmin: true }
  },
  {
    path: '/wecomcs/account',
    name: 'WeComCSAccount',
    component: () => import('@/views/channels/WeComCSAccounts.vue'),
    meta: { title: '企业微信客服', group: 'reach', icon: 'ChatDotRound', requiresAuth: true, requiresAdmin: true }
  }
]
