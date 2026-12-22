import { createRouter, createWebHashHistory } from 'vue-router'
import Layout from '@/layout/Layout.vue'
import { ensureBootstrap } from '@/utils/bootstrapState'
import { useUserStore } from '@/stores/user'
import { usePermissionStore } from '@/stores/permission'
import { ElMessage } from 'element-plus'
import { reportClientDeviceOnce } from '@/utils/clientDevice'
import { rtEnsureLoaded } from '@/utils/runtimeConfig'

const routeModules = import.meta.glob('./modules/*.js');

const lazyModule = (name) => {
  const key = `./modules/${name}.js`
  return routeModules[key] || null
}

const initRoutes = [
  {
    path: '/setup',
    name: 'InitSetup',
    component: () => import('@/views/setup/InitSetup.vue'),
    meta: { title: '系统初始化' }
  },
  {
    path: '/login',
    name: 'Login',
    component: () => import('@/views/Login.vue'),
    meta: { title: '登录' }
  },
  {
    path: '/help-center',
    name: 'HelpCenter',
    component: () => import('@/views/public/HelpCenter.vue'),
    meta: { title: '帮助中心', requiresAuth: false, public: true, hideLayout: true }
  },
  {
    path: '/chat/embed/default',
    name: 'ChatEmbed',
    component: () => import('@/views/chat/embed/Index.vue'),
    meta: { title: '在线客服', requiresAuth: false, public: true, hideLayout: true }
  },
  {
    path: '/chat/embed/:channel_ref',
    name: 'ChatEmbedChannel',
    component: () => import('@/views/chat/embed/Index.vue'),
    meta: { title: '在线客服', requiresAuth: false, public: true, hideLayout: true }
  },
  {
    path: '/chat/embed',
    redirect: '/chat/embed/default'
  },
  {
    path: '/chat/embed/',
    redirect: '/chat/embed/default'
  }
];

const moduleNames = [
  'email', 'telegram', 'qq', 'whatsapp', 'clue', 'system',
  'domainPool', 'shortLink', 'douyinCard', 'xiaohongshuCard', 'kuaishouCard',
  'xianyuCard', 'sms', 'livecode', 'tiktok',
  'abExperiment', 'batchOperation', 'churnPrediction',
  'customReport', 'customer360', 'customerEvent', 'customerSession',
  "oneid",
  'customerImportJob', 'aiInsightDraft', 'crossAccountSearch',
  'dashboardScreen', 'integration', 'marketingFlow', 'operationLog',
  'ragProductConfig', 'scriptTemplate', 'userSegment',
  'community', 'platformAccount', 'messageHub',
  "intentRecognition", 'dialogueMemory', 'sopAgent',
  "reachPipeline", 'wecomAccount',
  'inbox',
  'approvalTask',
  'badCase',
  'whatsappCloud',
  'dingtalkApp',
  "llmRouting", 'tagSegmentation', 'conversionFunnel',
  'aiProductivity',
  "knowledge",
  "aiAgent",
  "faq", 'sopTemplateKb',
  "knowledgeBase",
  "assetMarket",
  "assetBundle",
  "customerService",
  "chatChannel",
  "objection", 'persona',
  "customerJourney",
  "backup", 'securityAudit',
  "workflowOrchestrator",
  "feishu",
  "wecom",
  "wecomcs",
  "tuning",
  "systemUser",
  "role",
  "glossary", 'i18nStats',
  "ops",
  "geoTools",
  "analytics",
  "bridgeToken",
  "channels",
  "crm",
  "leads",
  "supplyChain",
  "browserAutomation",
  "orderDraft",
  "commerce",
  "salesWorkbench",
  'followups',
  "unknownQuestion",
  "llmReport",
  "kbConnector",
  "mcpCredential",
  "observabilityDashboard",
  "messageJourney",
  "templateMarket",
  "moduleMarket",
];

const eagerLoadedRoutes = [];
const _lazyRoutes = [];

const routes = [
  {
    path: '/',
    name: 'Layout',
    component: Layout,
    redirect: '/messageHub/list',
    children: [
      ...eagerLoadedRoutes,
      {
        path: 'profile',
        name: 'Profile',
        component: () => import('@/views/Profile.vue'),
        meta: { title: '个人资料', requiresAuth: true }
      },
      {
        path: 'notifications',
        name: 'Notifications',
        component: () => import('@/views/Notifications.vue'),
        meta: { title: '通知中心', requiresAuth: true }
      }
    ],
  },
  ...initRoutes,
  {
    path: '/telegram/group',
    redirect: '/telegram/account'
  },
  {
    path: '/oneid',
    redirect: '/oneid/list'
  },
  {
    path: '/system/permissions',
    redirect: '/system/users'
  },
  {
    path: '/businessAccountAuth/list',
    redirect: '/channels/accounts'
  },
  {
    path: '/:pathMatch(.*)*',
    name: 'NotFound',
    component: () => import('@/views/NotFound.vue'),
    meta: { title: '页面不存在', public: true }
  }
]

const router = createRouter({
  history: createWebHashHistory(),
  routes
})

const loadedModules = new Set();
const loadedRoutes = []

const pathToModule = {
  'dashboard': 'orderDraft',
  'sales-workbench': 'salesWorkbench',
  'douyin': 'douyinCard',
  'xiaohongshu': 'xiaohongshuCard',
  'kuaishou': 'kuaishouCard',
  'xianyu': 'xianyuCard',
  'douyin-card-stats': 'douyinCard',
  'xiaohongshu-card-stats': 'xiaohongshuCard',
  'kuaishou-card-stats': 'kuaishouCard',
  'xianyu-card-stats': 'xianyuCard',
  'tiktok-card-stats': 'tiktok',
  'asset-market': 'assetMarket',
  'asset-bundle': 'assetBundle',
  'unknown-questions': 'unknownQuestion',
  'reports': 'llmReport',
  'module-market': 'moduleMarket',
  'register': 'moduleMarket',
  'observability-dashboard': 'observabilityDashboard',
  'message-journey': 'messageJourney',
  'template-market': 'templateMarket',
  'subscription-wall': 'moduleMarket',
  'confidence': 'tuning',
  'humanize': 'tuning',
  'feedbackLoop': 'tuning',
  'whatsapp-cloud': 'whatsappCloud',
  'dingtalk-app': 'dingtalkApp',
  'i18n': 'i18nStats',
  'sop-template': 'sopTemplateKb',
  'ops-overview': 'ops',
  'sales-cockpit': 'ops',
  'supply-chain': 'supplyChain',
  'workflow-orchestrator': 'workflowOrchestrator',
  'geo-tools': 'geoTools',
  'geo': 'geoTools',
  'bridge': 'bridgeToken',
  'token': 'bridgeToken',
  'browser-automation': 'browserAutomation',
  'kb': 'kbConnector',
  'mcp': 'mcpCredential',
  'cap': 'kbConnector',
  'cron': 'browserAutomation',
  'sessions': 'browserAutomation',
  'status': 'browserAutomation',
  'tasks': 'browserAutomation',
};

async function ensureRouteLoaded(path) {
  const pathSegments = path.split('/').filter(Boolean);
  if (pathSegments.length === 0) return false

  const moduleName = pathToModule[pathSegments[0]] || pathSegments[0]
  if (!moduleNames.includes(moduleName)) return false
  if (loadedModules.has(moduleName)) return false

  try {
    const lazyFn = lazyModule(moduleName);
    if (!lazyFn) return false
    const mod = await lazyFn()
    if (!mod || !mod.default) {
      console.warn(`[router] 模块 ${moduleName} 加载失败或无 default 导出`)
      return false
    }
    const routes = Array.isArray(mod.default) ? mod.default : [mod.default]
    for (const r of routes) {
      try { router.addRoute('Layout', r) } catch { continue }
    }
    loadedModules.add(moduleName)
    return true
  } catch (e) {
    console.error(`[router] 模块 ${moduleName} 加载异常`, e)
    return false
  }
}

const readDeepLinkQueryText = (value) => {
  const raw = Array.isArray(value) ? value[0] : value
  return typeof raw === 'string' ? raw.trim() : ''
}

function isSupplyChainEmployeeDeepLink(to) {
  if (to.meta?.supplyChainEmployee === true || to.path === '/supplyChain/workspace' ||
    to.path.startsWith('/supplyChain/workspace/') || to.path.startsWith('/supplyChain/leads/') ||
    to.path.startsWith('/supply-chain/notifications/')) {
    return true
  }
  if (to.path === '/customer360/list') {
    return readDeepLinkQueryText(to.query?.id) !== '' && readDeepLinkQueryText(to.query?.tab) === 'communications'
  }
  if (to.path === '/messageHub/list') {
    return ['account_id', 'conversation_id', 'sender_id'].some(key => readDeepLinkQueryText(to.query?.[key]) !== '')
  }
  return false
}

router.beforeEach(async (to, from, next) => {
  const userStoreEarly = useUserStore()
  const hadTokenAtGuardStart = !!userStoreEarly.token
  const routeLoaded = await ensureRouteLoaded(to.path);

  if (to.path.startsWith('/system/')) {
    const extraModules = ['ragProductConfig', 'systemUser', 'role']
    for (const modName of extraModules) {
      if (loadedModules.has(modName)) continue
      try {
        const mod = await lazyModule(modName)()
        const moduleRoutes = mod.default || mod
        if (Array.isArray(moduleRoutes)) {
          moduleRoutes.forEach(route => {
            router.addRoute('Layout', route)
            loadedRoutes.push(route)
          })
        }
        loadedModules.add(modName)
      } catch (err) {
        console.error(`[Lazy Router] Failed to load ${modName}:`, err)
      }
    }
  }

  const isPublicPath = to.path === '/setup' || to.path === '/login' || to.path === '/register' || to.path.startsWith('/chat/embed');
  let isPublic = to.meta?.public === true || isPublicPath
  if (!isPublic) {
    const registered = router.getRoutes().find((r) => r.path === to.path)
    if (registered?.meta?.public === true) isPublic = true
  }

  if (!isPublic) {
    const { initialized } = await ensureBootstrap()
    if (!initialized) {
      next('/setup')
      return
    }    const userStore = useUserStore()
    if (hadTokenAtGuardStart && !userStoreEarly.token) {
      next('/login')
      return
    }
    await userStore.restoreSession()
    if (!userStore.isLoggedIn) {
      next('/login')
      return
    }
    await rtEnsureLoaded()
    if (!userStore.isLoggedIn || (hadTokenAtGuardStart && !userStoreEarly.token)) {
      next('/login')
      return
    }
    if (to.meta?.requiresAdmin && userStore.role !== 'admin') {
      ElMessage.error('无权访问（403）：仅管理员可使用该功能')
      next({ name: 'NotFound', query: { status: '403', from: to.fullPath }, replace: true })
      return
    }
    const permissionStore = usePermissionStore()
    try {
      await permissionStore.ensureMenus()
    } catch {
      if (hadTokenAtGuardStart && !userStoreEarly.token) {
        next('/login')
        return
      }
      if (userStore.role !== 'admin' && !['/profile', '/notifications'].includes(to.path)) {
        ElMessage.error('菜单权限加载失败，请稍后重试')
        next({ name: 'NotFound', query: { status: '403', from: to.fullPath, reason: 'menus-unavailable' }, replace: true })
        return
      }
    }
    if (hadTokenAtGuardStart && !userStoreEarly.token) {
      next('/login')
      return
    }
    if (userStore.role !== 'admin') {
      const personalPaths = ['/profile', '/notifications']
      const isPersonal = personalPaths.some(p => to.path === p || to.path.startsWith(p + '/'))
      const isSupplyChainEmployeePath = isSupplyChainEmployeeDeepLink(to)
      if (!isPersonal && !isSupplyChainEmployeePath && !permissionStore.canAccessPath(to.path)) {
        if (to.path === '/messageHub/list') {
          next({ path: permissionStore.getMenuReturnPath(undefined, to.path), replace: true })
          return
        }
        ElMessage.error('无权访问（403）：请联系管理员分配菜单权限')
        next({ name: 'NotFound', query: { status: '403', from: to.fullPath }, replace: true })
        return
      }
    }
  }

  if (isPublic) {
    const userStore = useUserStore()
    if (userStoreEarly.token || userStoreEarly.userInfo?.id) {
      try {
        const restored = await userStore.restoreSession()
        if (restored && userStore.isLoggedIn) {
          await rtEnsureLoaded()
          await usePermissionStore().ensureMenus()
        }
      } catch {
        if (userStoreEarly.token || userStoreEarly.userInfo?.id) {
          return
        }
      }
    }
  }

  if (isPublic && to.name === 'NotFound') {
    const { initialized } = await ensureBootstrap()
    if (!initialized) {
      next('/setup')
      return
    }
  }

  if (routeLoaded) {
    next({ path: to.path, query: to.query, hash: to.hash, replace: true })
  } else {
    if (to.matched.length === 0) {
      next({ name: 'NotFound', replace: true })
    } else {
      next()
    }
  }
})
router.afterEach(() => {
  reportClientDeviceOnce()
})

export { ensureRouteLoaded, isSupplyChainEmployeeDeepLink }

export default router
