export default [
  {
    path: '/xiaohongshuCard',
    name: 'XiaohongshuCardLegacy',
    redirect: '/inbox/list',
    meta: { title: '统一收件箱', group: 'workspace', icon: 'Picture' }
  },
  {
    path: '/xiaohongshu/stats',
    name: 'XiaohongshuStatsLegacy',
    redirect: '/inbox/list',
    meta: { title: '统一收件箱', group: 'workspace', icon: 'DataAnalysis' }
  },
  {
    path: '/xiaohongshu-card-stats/:id',
    name: 'XiaohongshuCardStatsLegacy',
    redirect: '/inbox/list',
    meta: { title: '统一收件箱', group: 'workspace', icon: 'DataAnalysis' }
  }
]
