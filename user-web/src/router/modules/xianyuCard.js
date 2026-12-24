export default [
  {
    path: '/xianyuCard',
    name: 'XianyuCardLegacy',
    redirect: '/inbox/list',
    meta: { title: '统一收件箱', group: 'workspace', icon: 'ShoppingBag' }
  },
  {
    path: '/xianyu/stats',
    name: 'XianyuStatsLegacy',
    redirect: '/inbox/list',
    meta: { title: '统一收件箱', group: 'workspace', icon: 'DataAnalysis' }
  },
  {
    path: '/xianyu-card-stats/:id',
    name: 'XianyuCardStatsLegacy',
    redirect: '/inbox/list',
    meta: { title: '统一收件箱', group: 'workspace', icon: 'DataAnalysis' }
  }
]
