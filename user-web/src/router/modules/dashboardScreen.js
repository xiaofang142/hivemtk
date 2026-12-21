const listPath = '/dashboardScreen/list'
const loadList = () => import('@/views/dashboardScreen/List.vue')

export default [
  {
    path: '/dashboardScreen/list',
    name: 'DashboardScreenList',
    component: loadList,
    meta: { title: '数据大屏', group: 'dataAnalysis', icon: 'DataBoard', requiresAuth: true }
  },
  {
    path: '/dashboardScreen/builder',
    name: 'DashboardScreenBuilder',
    components: { default: () => import('@/views/dashboardScreen/Builder.vue'), list: loadList },
    meta: { title: '大屏构建', group: 'dataAnalysis', icon: 'SetUp', requiresAuth: true, listEditor: listPath }
  }
]
