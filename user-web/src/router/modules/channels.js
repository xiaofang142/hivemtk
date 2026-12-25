export default [
  {
    path: '/channels/access',
    name: 'ChannelAccess',
    component: () => import('@/views/channels/index.vue'),
    meta: { title: '渠道接入配置', group: 'channel', icon: 'Link', requiresAuth: true, requiresAdmin: true }
  },
  {
    path: '/channels/adapters',
    name: 'ChannelAdapterAccounts',
    component: () => import('@/views/channels/index.vue'),
    meta: { title: '平台应用凭据', group: 'channel', icon: 'Lock', requiresAuth: true, requiresAdmin: true }
  },
  {
    path: '/channels/accounts',
    name: 'ChannelAccountManage',
    component: () => import('@/views/channels/index.vue'),
    meta: { title: '渠道账号管理', group: 'channel', icon: 'Connection', requiresAuth: true }
  },
  {
    path: '/channels/manage',
    name: 'ChannelManage',
    component: () => import('@/views/channels/index.vue'),
    meta: { title: '渠道管理', group: 'channel', icon: 'Grid', requiresAuth: true }
  },
  {
    path: '/channels/identify-codes',
    name: 'ChannelIdentifyCodeManage',
    component: () => import('@/views/channels/index.vue'),
    meta: { title: '账号识别码管理', group: 'channel', icon: 'Key', requiresAuth: true, requiresAdmin: true }
  }
]
