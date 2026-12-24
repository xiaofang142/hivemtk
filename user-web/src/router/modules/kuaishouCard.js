export default [
  {
    path: '/kuaishouCard',
    name: 'KuaishouCardLegacy',
    redirect: '/inbox/list',
    meta: { title: '统一收件箱', group: 'workspace', icon: 'ChatDotRound' }
  },
  {
    path: '/kuaishou/stats',
    name: 'KuaishouStatsLegacy',
    redirect: '/inbox/list',
    meta: { title: '统一收件箱', group: 'workspace', icon: 'DataAnalysis' }
  },
  {
    path: '/kuaishou-card-stats/:id',
    name: 'KuaishouCardStatsLegacy',
    redirect: '/inbox/list',
    meta: { title: '统一收件箱', group: 'workspace', icon: 'DataAnalysis' }
  }
]
