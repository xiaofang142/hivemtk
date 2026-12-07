export default [
  {
    path: '/message-journey',
    name: 'MessageJourney',
    component: () => import('@/views/messageJourney/Index.vue'),
    meta: { title: '消息旅程监测', group: 'system', icon: 'Odometer', requiresAuth: true, requiresAdmin: true }
  }
]
