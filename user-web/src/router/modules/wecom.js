export default [
  {
    path: '/wecom',
    name: 'WeCom',
    redirect: '/wecom/application',
    meta: { title: '企业微信自建应用', group: 'reach', icon: 'ChatDotRound', requiresAuth: true, requiresAdmin: true }
  },
  {
    path: '/wecom/application',
    name: 'WeComApplication',
    component: () => import('@/views/channels/WeComApplications.vue'),
    meta: { title: '企业微信自建应用', group: 'reach', icon: 'ChatDotRound', requiresAuth: true, requiresAdmin: true }
  }
]
