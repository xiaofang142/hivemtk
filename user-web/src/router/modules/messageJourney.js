export default [
  {
    path: '/message-journey',
    name: 'MessageJourney',
    component: () => import('@/views/messageJourney/Index.vue'),
    meta: { title: '消息旅程监测', group: 'system', icon: 'Odometer', requiresAuth: true, requiresAdmin: true }
  },
  {
    path: '/message-journey/reviews',
    name: 'MessageJourneyReviews',
    component: () => import('@/views/messageJourney/Reviews.vue'),
    meta: { title: '质量复核', group: 'system', icon: 'Checked', requiresAuth: true, requiresAdmin: true }
  }
]
