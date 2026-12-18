export default [
  {
    path: '/supplyChain/config',
    name: 'SupplyChainConfig',
    component: () => import('@/views/supplyChain/SupplyChainConfig.vue'),
    meta: { title: '供应链智能体', group: 'customer', icon: 'Connection', requiresAuth: true, requiresAdmin: true }
  },
  {
    path: '/supplyChain/workspace',
    name: 'SupplyChainWorkspace',
    component: () => import('@/views/supplyChain/SupplyChainWorkspace.vue'),
    meta: { title: '供应链智能体工作台', group: 'customer', icon: 'DataAnalysis', requiresAuth: true }
  },
  {
    path: '/supplyChain/leads/:notificationId',
    name: 'SupplyChainLeadDetail',
    component: () => import('@/views/supplyChain/SupplyChainWorkspace.vue'),
    props: route => ({
      initialMode: 'lead',
      notificationId: route.params.notificationId,
      customerId: route.query.customer_id || ''
    }),
    meta: { title: '供应链线索详情', group: 'customer', icon: 'Connection', requiresAuth: true }
  }
]
