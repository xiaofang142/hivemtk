export function buildEmailProviderCatalog(t) {
  return [
    {
      id: 1,
      name: '163邮箱',
      vendor: '网易',
      smtp: 'smtp.163.com',
      ports: [{ value: 465, type: 'ssl' }, { value: 994, type: 'ssl' }],
      authSummary: '网页端开启SMTP服务获取授权码',
      authNotes: [
        '登录 mail.163.com → 设置 → POP3/SMTP/IMAP',
        '开启 IMAP/SMTP 服务',
        '通过手机验证获取授权码'
      ],
      registerUrl: 'https://mail.163.com'
    },
    {
      id: 2,
      name: '126邮箱',
      vendor: '网易',
      smtp: 'smtp.126.com',
      ports: [{ value: 465, type: 'ssl' }],
      authSummary: '独立授权码验证体系',
      authNotes: [
        '登录 mail.126.com → 设置 → 客户端授权密码',
        '启用授权码功能',
        '每个客户端需单独配置'
      ],
      registerUrl: 'https://mail.126.com'
    },
    {
      id: 3,
      name: 'Yeah邮箱',
      vendor: '网易',
      smtp: 'smtp.yeah.net',
      ports: [{ value: 25, type: 'plain' }],
      authSummary: '与163共用认证体系',
      authNotes: [
        '认证流程与163邮箱相同',
        '使用网易统一账号体系'
      ],
      registerUrl: 'https://mail.yeah.net'
    },
    {
      id: 4,
      name: 'QQ邮箱',
      vendor: '腾讯',
      smtp: 'smtp.qq.com',
      ports: [{ value: 465, type: 'ssl' }, { value: 587, type: 'tls' }],
      authSummary: '需生成专属SMTP授权码',
      authNotes: [
        '登录 mail.qq.com → 设置 → 账户',
        '开启 POP3/SMTP 服务',
        '生成16位授权码替代密码'
      ],
      registerUrl: 'https://mail.qq.com'
    },
    {
      id: 5,
      name: '新浪邮箱',
      vendor: '新浪',
      smtp: 'smtp.sina.com',
      ports: [{ value: 25, type: 'plain' }],
      authSummary: '网页端开启SMTP功能',
      authNotes: [
        '登录 mail.sina.com.cn → 设置 → 客户端设置',
        '开启 SMTP 发送功能'
      ],
      registerUrl: 'https://mail.sina.com.cn'
    },
    {
      id: 6,
      name: '139邮箱',
      vendor: '中国移动',
      smtp: 'smtp.139.com',
      ports: [{ value: 465, type: 'ssl' }],
      authSummary: '绑定手机号获取权限',
      authNotes: [
        '需使用移动手机号注册',
        '登录后自动开通SMTP服务',
        '支持手机号免密登录'
      ],
      registerUrl: 'https://mail.10086.cn'
    },
    {
      id: 7,
      name: 'Gmail',
      vendor: 'Google',
      smtp: 'smtp.gmail.com',
      ports: [{ value: 587, type: 'tls' }],
      authSummary: t('businessCopy.email.gmail.summary'),
      authNotes: [
        t('businessCopy.email.gmail.twoStepVerification'),
        t('businessCopy.email.gmail.createAppPassword'),
        t('businessCopy.email.gmail.accountAvailability')
      ],
      authHelpUrl: 'https://support.google.com/accounts/answer/185833',
      registerUrl: 'https://mail.google.com'
    },
    {
      id: 8,
      name: 'Outlook',
      vendor: 'Microsoft',
      smtp: 'smtp.office365.com',
      ports: [{ value: 587, type: 'tls' }],
      authSummary: '微软账户双重验证',
      authNotes: [
        '登录 Microsoft 账户 → 安全',
        '启用双重验证',
        '生成应用专用密码'
      ],
      registerUrl: 'https://outlook.live.com'
    },
    {
      id: 9,
      name: 'Yahoo',
      vendor: 'Yahoo',
      smtp: 'smtp.mail.yahoo.com',
      ports: [{ value: 465, type: 'ssl' }],
      authSummary: '生成应用专用密码',
      authNotes: [
        '登录 Yahoo 账户 → 账号安全',
        '生成应用专用密码',
        '替代邮箱密码使用'
      ],
      registerUrl: 'https://mail.yahoo.com'
    },
    {
      id: 10,
      name: 'AOL',
      vendor: 'Verizon',
      smtp: 'smtp.aol.com',
      ports: [{ value: 587, type: 'tls' }],
      authSummary: '国际通用认证',
      authNotes: ['使用标准邮箱密码认证', '可能需要启用安全登录'],
      registerUrl: 'https://mail.aol.com'
    },
    {
      id: 11,
      name: 'GMX',
      vendor: 'United Internet',
      smtp: 'smtp.gmx.com',
      ports: [{ value: 465, type: 'ssl' }],
      authSummary: '德国老牌邮箱服务',
      authNotes: ['使用邮箱完整地址作为用户名', '支持标准SMTP认证'],
      registerUrl: 'https://www.gmx.com'
    }
  ]
}
