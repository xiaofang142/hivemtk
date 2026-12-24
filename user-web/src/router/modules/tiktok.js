export default [
  {
    path: '/tiktok',
    name: 'TikTokLegacy',
    redirect: '/inbox/list',
    meta: { title: '统一收件箱', group: 'workspace', icon: 'VideoPlay' }
  },
  {
    path: '/tiktok/list',
    name: 'TikTokListLegacy',
    redirect: '/inbox/list',
    meta: { title: '统一收件箱', group: 'workspace', icon: 'VideoPlay', requiresAuth: true }
  },
  {
    path: '/tiktok/stats',
    name: 'TikTokStatsLegacy',
    redirect: '/inbox/list',
    meta: { title: '统一收件箱', group: 'workspace', icon: 'DataAnalysis', requiresAuth: true }
  },
  {
    path: '/tiktok-card-stats/:id',
    name: 'TikTokCardStatsLegacy',
    redirect: '/inbox/list',
    meta: { title: '统一收件箱', group: 'workspace', icon: 'DataAnalysis', requiresAuth: true },
    props: true
  }
]
