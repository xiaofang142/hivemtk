export default [
  {
    path: '/douyinCard',
    name: 'DouyinCardLegacy',
    redirect: '/inbox/list',
    meta: { title: '统一收件箱', group: 'workspace', icon: 'VideoPlay' }
  },
  {
    path: '/douyin/stats',
    name: 'DouyinStatsLegacy',
    redirect: '/inbox/list',
    meta: { title: '统一收件箱', group: 'workspace', icon: 'DataAnalysis' }
  },
  {
    path: '/douyin-card-stats/:id',
    name: 'DouyinCardStatsLegacy',
    redirect: '/inbox/list',
    meta: { title: '统一收件箱', group: 'workspace', icon: 'DataAnalysis' }
  }
]
