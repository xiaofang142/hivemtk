const channelAccountMeta = { title: '渠道账号', group: 'channel', requiresAuth: true }
const messageHubMeta = { title: '消息中心', group: 'workspace', requiresAuth: true }
const inboxMeta = { title: '统一收件箱', group: 'workspace', requiresAuth: true }
const channelAccountAdminMeta = { title: '渠道账号', group: 'channel', requiresAuth: true, requiresAdmin: true }

function redirectRoutes(paths, redirect, meta) {
  return paths.map(path => ({ path, redirect, meta }))
}

export default [
  ...redirectRoutes([
    '/platformAccount',
    '/platformAccount/list',
    '/telegram',
    '/telegram/account',
    '/telegram/gate',
    '/telegram/group',
    '/qq',
    '/qq/account',
    '/feishu',
    '/feishu/account',
    '/whatsapp',
    '/whatsapp/account',
    '/whatsapp-cloud',
    '/wecomAccount',
    '/wecomAccount/list',
    '/wecomAccount/data',
    '/dingtalk-app',
    '/businessAccountAuth/list'
  ], '/channels/accounts', channelAccountMeta),
  ...redirectRoutes([
    '/wecom',
    '/wecom/application',
    '/wecomcs',
    '/wecomcs/account'
  ], '/channels/accounts', channelAccountAdminMeta),
  ...redirectRoutes([
    '/whatsapp/drafts',
    '/whatsapp/jobs',
    '/whatsapp/group-messaging',
    '/whatsapp/bulk-matrix'
  ], '/messageHub/list', messageHubMeta),
  ...redirectRoutes([
    '/community',
    '/community/list',
    '/whatsapp/lead-group-selection',
    '/douyinCard',
    '/douyin/stats',
    '/douyin-card-stats/:id',
    '/kuaishouCard',
    '/kuaishou/stats',
    '/kuaishou-card-stats/:id',
    '/xiaohongshuCard',
    '/xiaohongshu/stats',
    '/xiaohongshu-card-stats/:id',
    '/xianyuCard',
    '/xianyu/stats',
    '/xianyu-card-stats/:id',
    '/tiktok',
    '/tiktok/list',
    '/tiktok/stats',
    '/tiktok-card-stats/:id'
  ], '/inbox/list', inboxMeta)
]
