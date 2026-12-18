const leadProps = route => ({
  initialMode: 'lead',
  notificationId: route.params.notificationId || '',
  recipientId: route.params.recipientId || route.query.recipient_id || route.query.recipientId || '',
  customerId: route.query.customer_id || ''
})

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
    meta: { title: '供应链智能体工作台', group: 'customer', icon: 'DataAnalysis', requiresAuth: true, supplyChainEmployee: true }
  },
  {
    path: '/supply-chain/notifications/:notificationId/recipients/:recipientId',
    name: 'SupplyChainNotificationDetail',
    component: () => import('@/views/supplyChain/SupplyChainWorkspace.vue'),
    props: leadProps,
    meta: { title: '供应链线索详情', group: 'customer', icon: 'Connection', requiresAuth: true, supplyChainEmployee: true }
  },
  {
    path: '/supplyChain/leads/:notificationId/recipients/:recipientId',
    name: 'SupplyChainLeadRecipientDetail',
    component: () => import('@/views/supplyChain/SupplyChainWorkspace.vue'),
    props: leadProps,
    meta: { title: '供应链线索详情', group: 'customer', icon: 'Connection', requiresAuth: true, supplyChainEmployee: true }
  },
  {
    path: '/supplyChain/leads/:notificationId',
    name: 'SupplyChainLeadDetail',
    component: () => import('@/views/supplyChain/SupplyChainWorkspace.vue'),
    props: leadProps,
    meta: { title: '供应链线索详情', group: 'customer', icon: 'Connection', requiresAuth: true, supplyChainEmployee: true }
  }
]
