export default [
  {
    path: '/whatsapp',
    name: 'WhatsappLegacy',
    redirect: '/channels/accounts',
    meta: { title: '渠道账号', group: 'channel', icon: 'ChatDotRound' }
  },
  {
    path: '/whatsapp/account',
    name: 'WhatsappAccountLegacy',
    redirect: '/channels/accounts',
    meta: { title: '渠道账号', group: 'channel', icon: 'Cpu' }
  },
  {
    path: '/whatsapp/drafts',
    name: 'WhatsappDraftsLegacy',
    redirect: '/messageHub/list',
    meta: { title: '消息中心', group: 'workspace', icon: 'Document' }
  },
  {
    path: '/whatsapp/jobs',
    name: 'WhatsappJobsLegacy',
    redirect: '/messageHub/list',
    meta: { title: '消息中心', group: 'workspace', icon: 'Promotion' }
  },
  {
    path: '/whatsapp/lead-group-selection',
    name: 'LeadGroupSelectionLegacy',
    redirect: '/inbox/list',
    meta: { title: '统一收件箱', group: 'workspace', icon: 'User', requiresAuth: true }
  },
  {
    path: '/whatsapp/group-messaging',
    name: 'BulkMessagingLegacy',
    redirect: '/messageHub/list',
    meta: { title: '消息中心', group: 'workspace', icon: 'ChatLineRound', requiresAuth: true }
  },
  {
    path: '/whatsapp/bulk-matrix',
    name: 'WhatsappBulkMatrixLegacy',
    redirect: '/messageHub/list',
    meta: { title: '消息中心', group: 'workspace', icon: 'Grid', requiresAuth: true }
  }
]
