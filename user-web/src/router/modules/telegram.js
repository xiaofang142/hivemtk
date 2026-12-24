export default [
  {
    path: '/telegram',
    name: 'TelegramLegacy',
    redirect: '/channels/accounts',
    meta: { title: '渠道账号', group: 'channel', icon: 'ChatDotRound' }
  },
  {
    path: '/telegram/account',
    name: 'TelegramAccountLegacy',
    redirect: '/channels/accounts',
    meta: { title: '渠道账号', group: 'channel', icon: 'Cpu' }
  },
  {
    path: '/telegram/gate',
    name: 'TelegramGateLegacy',
    redirect: '/channels/accounts',
    meta: { title: '渠道账号', group: 'channel', icon: 'Lock' }
  }
]
