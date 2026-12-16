export default [
  {
    path: '/leads/notify-routes',
    redirect: '/system/users',
    meta: { title: '员工通知设置', group: 'lead', icon: 'Bell', requiresAuth: true, hidden: true }
  },
  {
    path: '/leads/evidence',
    name: 'LeadEvidence',
    component: () => import('@/views/leads/Evidence.vue'),
    meta: { title: '判定证据回放', group: 'lead', icon: 'Document', requiresAuth: true }
  },
  {
    path: '/leads/archive',
    name: 'LeadArchive',
    component: () => import('@/views/leads/Archive.vue'),
    meta: { title: '线索归档', group: 'lead', icon: 'FolderChecked', requiresAuth: true }
  },
  {
    path: '/leads/scoped-list',
    name: 'LeadScopedList',
    component: () => import('@/views/leads/ScopedList.vue'),
    meta: { title: '权限内客户与消息', group: 'lead', icon: 'List', requiresAuth: true }
  },
  {
    path: '/leads/mining-agents',
    name: 'LeadMiningAgents',
    component: () => import('@/views/leads/MiningAgents.vue'),
    meta: { title: '线索发现智能体', group: 'lead', icon: 'AiPin', requiresAuth: true }
  }
]
