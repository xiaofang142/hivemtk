import { watch } from 'vue'
import { createRouter, createWebHistory } from 'vue-router'
import i18n from '../i18n/index.js'

const SITE = 'HiveMTK · 私域 AI 营销操作系统'

const routes = [
  {
    path: '/',
    name: 'Home',
    component: () => import('../views/HomePage.vue'),
    meta: {
      title: 'HiveMTK · 让每条咨询，都有下一步。',
      description: '在同一个收件箱里，用 AI 回复咨询、发现销售线索、整理客户偏好。在线体验 HiveMTK，或部署到自己的服务器。',
      keywords: 'HiveMTK,私域运营系统,统一收件箱,AI 回复,AI 线索,AI 客户,私有化部署',
    },
  },
  {
    path: '/docs',
    name: 'Docs',
    component: () => import('../views/DocsPage.vue'),
    meta: {
      title: '技术说明',
      description: 'HiveMTK 技术说明：多层级架构、功能模块、业务逻辑、消息数据流向与 API 接入。',
      keywords: 'HiveMTK技术文档,架构模块,功能清单,业务逻辑,数据流向,消息总线,消息总线API',
    },
  },
  {
    path: '/deploy',
    name: 'Deploy',
    component: () => import('../views/DeployPage.vue'),
    meta: {
      title: '部署指南',
      description: 'HiveMTK 私有化部署指南：准备运行环境，配置数据库、渠道与业务模块。',
      keywords: 'HiveMTK部署,私有化部署,Docker,源码部署',
    },
  },
  {
    path: '/features',
    name: 'Features',
    component: () => import('../views/FeaturesPage.vue'),
    meta: {
      title: '核心能力',
      description: 'HiveMTK 核心能力：统一消息接入、会话工作台、知识库、AI 与营销触达，按业务组合模块。',
      keywords: 'HiveMTK功能,模块化,消息接入,收件箱,知识库,AI模块',
    },
  },
  {
    path: '/modules',
    name: 'Modules',
    component: () => import('../views/ModulesPage.vue'),
    meta: {
      title: '功能架构',
      description: 'HiveMTK 功能架构：7 个基础模块与 17 个可选模块，了解能力域、组合方式与依赖关系。',
      keywords: 'HiveMTK功能模块,module_bindings,基础模块,可选模块,模块依赖',
    },
  },
  {
    path: '/pricing',
    name: 'Pricing',
    component: () => import('../views/PricingPage.vue'),
    meta: {
      title: '功能模块',
      description: 'HiveMTK 功能模块：按业务场景选择基础与可选能力，了解部署与交付方案。',
      keywords: 'HiveMTK模块,功能模块,能力边界',
    },
  },
  {
    path: '/toolchain',
    name: 'Toolchain',
    component: () => import('../views/ToolchainPage.vue'),
    meta: {
      title: '技术架构',
      description: 'HiveMTK 技术架构：Go 五层后端、统一消息总线、HTTP outbox 投递、模块注册与可选 AI 能力。',
      keywords: 'HiveMTK技术架构,Go五层架构,消息总线,outbox,模块注册',
    },
  },
  {
    path: '/workflow',
    name: 'Workflow',
    component: () => import('../views/WorkflowPage.vue'),
    meta: {
      title: '业务流程',
      description: 'HiveMTK 业务流程：消息入站、身份校验、协议归一、消息落库、收件箱投影、路由决策与出站回执。',
      keywords: 'HiveMTK业务流程,消息入站,归一化,message_hub,outbox ack',
    },
  },
  {
    path: '/faq',
    name: 'FAQ',
    component: () => import('../views/FaqPage.vue'),
    meta: {
      title: '常见问题',
      description: 'HiveMTK 常见问题：部署、数据边界、消息总线、模块能力与开源使用说明。',
      keywords: 'HiveMTK FAQ,部署,消息总线,模块,开源',
    },
  },
  {
    path: '/:pathMatch(.*)*',
    name: 'NotFound',
    component: () => import('../views/NotFoundPage.vue'),
    meta: {
      title: '页面未找到',
      description: '您访问的页面不存在，请返回 HiveMTK 首页。',
      robots: 'noindex, follow',
    },
  },
]

const router = createRouter({
  history: createWebHistory(import.meta.env.BASE_URL),
  routes,
  scrollBehavior(to, from, savedPosition) {
    if (savedPosition) return savedPosition
    if (to.hash) {
      const target = document.getElementById(to.hash.slice(1))
      if (!target) return false
      const top = parseFloat(getComputedStyle(target).scrollMarginTop) || 0
      const behavior = window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'instant' : 'smooth'
      return { el: target, top, behavior }
    }
    return { top: 0 }
  },
})

function ensureMeta(attr, key, value) {
  if (!value) return
  let el = document.querySelector(`meta[${attr}="${key}"]`)
  if (!el) {
    el = document.createElement('meta')
    el.setAttribute(attr, key)
    document.head.appendChild(el)
  }
  el.setAttribute('content', value)
}

function ensureCanonical(href) {
  let link = document.querySelector('link[rel="canonical"]')
  if (!link) {
    link = document.createElement('link')
    link.setAttribute('rel', 'canonical')
    document.head.appendChild(link)
  }
  link.setAttribute('href', href)
}

function updateMetadata(to) {
  const home = to.name === 'Home'
  const { title, description, keywords, robots } = to.meta
  const summary = home ? i18n.global.t(description) : description
  document.title = home ? i18n.global.t(title) : title ? `${title} - ${SITE}` : SITE
  ensureMeta('name', 'theme-color', home ? '#081d1b' : '#FAF7F2')
  ensureMeta('name', 'description', summary)
  ensureMeta('name', 'keywords', home ? i18n.global.t(keywords) : keywords)
  ensureMeta('name', 'robots', robots || 'index, follow, max-image-preview:large, max-snippet:-1, max-video-preview:-1')
  ensureMeta('property', 'og:title', document.title)
  ensureMeta('property', 'og:description', summary)
  ensureMeta('property', 'og:url', window.location.origin + to.fullPath)
  ensureMeta('name', 'twitter:title', document.title)
  ensureMeta('name', 'twitter:description', summary)
  ensureCanonical(window.location.origin + to.path)
}

router.afterEach(updateMetadata)
watch(i18n.global.locale, () => {
  if (router.currentRoute.value.name === 'Home') updateMetadata(router.currentRoute.value)
})

export default router
