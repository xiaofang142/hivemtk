const notificationDetailProps = route => ({
  initialMode: 'lead',
  notificationId: route.params.notificationId || '',
  recipientId: route.params.recipientId || route.query.recipient_id || route.query.recipientId || '',
  customerId: route.query.customer_id || ''
})

function notificationDetailPath(notificationId, recipientId) {
  return `/supply-chain/notifications/${encodeURIComponent(String(notificationId || ''))}/recipients/${encodeURIComponent(String(recipientId || ''))}`
}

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
    props: notificationDetailProps,
    meta: { title: '供应链线索详情', group: 'customer', icon: 'Connection', requiresAuth: true, supplyChainEmployee: true }
  },
  {
    path: '/supplyChain/leads/:notificationId/recipients/:recipientId',
    name: 'SupplyChainLeadRecipientDetail',
    redirect: to => ({
      path: notificationDetailPath(to.params.notificationId, to.params.recipientId),
      query: to.query
    }),
    meta: { title: '供应链线索详情', group: 'customer', icon: 'Connection', requiresAuth: true, supplyChainEmployee: true }
  },
  {
    path: '/supplyChain/leads/:notificationId',
    name: 'SupplyChainLeadDetail',
    redirect: to => {
      const recipientId = to.query.recipient_id || to.query.recipientId
      if (recipientId) {
        return {
          path: notificationDetailPath(to.params.notificationId, recipientId),
          query: to.query
        }
      }
      return {
        path: '/supplyChain/workspace',
        query: { ...to.query, mode: 'lead', notification_id: to.params.notificationId }
      }
    },
    meta: { title: '供应链线索详情', group: 'customer', icon: 'Connection', requiresAuth: true, supplyChainEmployee: true }
  }
]
