<template>
  <router-view v-if="hideChrome" />
  <el-container
    v-else
    class="app-shell"
  >
    <MessageNotification />
    <SubscriptionBanner />

    
    <el-header class="app-header">
      <div class="brand">
        <span class="brand-mark" />
        <span class="brand-text">{{ t('system.appName') }}</span>
      </div>

      <el-menu
        :default-active="activeTopMenu"
        mode="horizontal"
        :ellipsis="false"
        class="top-menu"
        @select="handleTopMenuSelect"
      >
        <el-menu-item
          v-for="menu in permissionStore.navigationMenus"
          :key="menu.key"
          :index="menu.key"
          :data-module="menu.key"
        >
          <el-icon><component :is="resolveRouteIcon(menu.icon)" /></el-icon>
          <span>{{ t('menu.' + menu.key) }}</span>
        </el-menu-item>
      </el-menu>

      
      <div
        v-if="userStore.isLoggedIn"
        class="notif-bell"
        role="button"
        tabindex="0"
        aria-label="通知"
        @click="router.push({ name: 'Notifications' })"
        @keydown.enter.prevent="router.push({ name: 'Notifications' })"
        @keydown.space.prevent="router.push({ name: 'Notifications' })"
      >
        <el-badge
          :value="unreadCount"
          :hidden="unreadCount === 0"
          :max="99"
        >
          <el-icon :size="20">
            <Bell />
          </el-icon>
        </el-badge>
      </div>

      <div
        v-if="canShowGeoAlerts"
        class="notif-bell geo-alert-bell"
        role="button"
        tabindex="0"
        aria-label="GEO 告警"
        :title="`GEO 告警：${geoAlertCount} 条未确认`"
        @click="router.push('/geo-tools/alerts')"
        @keydown.enter.prevent="router.push('/geo-tools/alerts')"
        @keydown.space.prevent="router.push('/geo-tools/alerts')"
      >
        <el-badge
          :value="geoAlertCount"
          :hidden="geoAlertCount === 0"
          :max="99"
        >
          <el-icon
            :size="20"
            color="#e6a23c"
          >
            <Warning />
          </el-icon>
        </el-badge>
      </div>

      
      <div
        v-if="userStore.isLoggedIn"
        class="user-area"
      >
        <el-button
          v-if="integrationFinderEntries.length"
          size="small"
          plain
          data-testid="integration-finder"
          @click="integrationFinderOpen = true"
        >
          {{ t('navigationGuide.integrationFinder.trigger') }}
        </el-button>
        <LanguageSwitcher />
        <el-dropdown
          trigger="click"
          @command="handleUserCommand"
        >
          <span class="user-dropdown">
            <el-avatar
              :size="30"
              class="user-avatar"
            >{{ userStore.username?.charAt(0) || 'U' }}</el-avatar>
            <span class="user-name">{{ userStore.username }}</span>
            <el-icon class="el-icon--right"><arrow-down /></el-icon>
          </span>
          <template #dropdown>
            <el-dropdown-menu>
              <el-dropdown-item command="profile">
                <el-icon><User /></el-icon>{{ t('layout.profile') }}
              </el-dropdown-item>
              <el-dropdown-item command="help-center">
                <el-icon><QuestionFilled /></el-icon>{{ t('layout.helpCenter') }}
              </el-dropdown-item>
              <el-dropdown-item
                command="global-tour"
                divided
              >
                <el-icon><Compass /></el-icon>{{ t('layout.globalTour') }}
              </el-dropdown-item>
              <el-dropdown-item command="page-tour">
                <el-icon><Guide /></el-icon>{{ t('layout.pageTour') }}
              </el-dropdown-item>
              <el-dropdown-item
                v-if="activeTopMenu"
                command="module-tour"
              >
                <el-icon><Guide /></el-icon>{{ t('navigationGuide.moduleTour') }}
              </el-dropdown-item>
              <el-dropdown-item
                command="logout"
                divided
              >
                <el-icon><SwitchButton /></el-icon>{{ t('layout.logout') }}
              </el-dropdown-item>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
      </div>

      
      <div
        v-else
        class="login-button"
        role="button"
        tabindex="0"
        @click="handleLogin"
        @keydown.enter.prevent="handleLogin"
        @keydown.space.prevent="handleLogin"
      >
        <el-icon><User /></el-icon>
        <span>{{ t('layout.login') }}</span>
      </div>
    </el-header>

    <el-dialog
      v-if="integrationFinderOpen && integrationFinderEntries.length"
      v-model="integrationFinderOpen"
      :title="t('navigationGuide.integrationFinder.title')"
      width="560px"
      class="integration-finder-dialog"
    >
      <p class="integration-finder-intro">
        {{ t('navigationGuide.integrationFinder.description') }}
      </p>
      <nav
        class="integration-finder-list"
        :aria-label="t('navigationGuide.integrationFinder.title')"
      >
        <router-link
          v-for="entry in integrationFinderEntries"
          :key="entry.path"
          class="integration-finder-link"
          :to="entry.path"
          @click="integrationFinderOpen = false"
        >
          {{ t(entry.labelKey) }}
        </router-link>
      </nav>
    </el-dialog>

    <el-container class="app-body">
      <el-aside
        v-if="currentTopMenu?.children?.length"
        :width="sidebarCollapsed ? '64px' : '240px'"
        class="app-aside"
        :class="{ 'is-collapsed': sidebarCollapsed }"
      >
        <div class="aside-brand">
          <el-icon v-show="!sidebarCollapsed">
            <Menu />
          </el-icon>
          <span v-show="!sidebarCollapsed">{{ t('menu.' + currentTopMenu.key) }}</span>
          <el-button
            class="collapse-btn"
            :class="{ 'collapse-btn--collapsed': sidebarCollapsed }"
            text
            :title="sidebarCollapsed ? t('layout.expandMenu') : t('layout.collapseMenu')"
            @click="toggleSidebar"
          >
            <el-icon><Fold v-if="!sidebarCollapsed" /><Expand v-else /></el-icon>
          </el-button>
        </div>
        <el-scrollbar>
          <el-menu
            ref="sidebarMenu"
            :default-active="activeSubMenu"
            :unique-opened="false"
            :collapse="sidebarCollapsed"
            :collapse-transition="true"
            mode="vertical"
            @select="handleSubMenuSelect"
          >
            <template
              v-for="subMenu in currentTopMenu.children"
              :key="subMenu.key"
            >
              <sub-menu-item :menu="subMenu" />
            </template>
          </el-menu>
        </el-scrollbar>
      </el-aside>

      
      <el-main class="app-main">
        <nav
          v-if="breadcrumb.length"
          class="breadcrumb-wrap"
          :aria-label="t('navigation.breadcrumb')"
        >
          <ol class="breadcrumb-list">
            <li
              v-for="(crumb, index) in breadcrumb"
              :key="crumb.key"
              class="breadcrumb-item"
            >
              <span
                v-if="index"
                class="breadcrumb-separator"
                aria-hidden="true"
              >/</span>
              <router-link
                v-if="crumb.to"
                :to="crumb.to"
                class="breadcrumb-link"
              >
                {{ crumb.label }}
              </router-link>
              <span
                v-else
                :aria-current="index === breadcrumb.length - 1 ? 'page' : undefined"
              >
                {{ crumb.label }}
              </span>
            </li>
          </ol>
        </nav>
        <list-editor-outlet />
      </el-main>
    </el-container>
  </el-container>
</template>

<script setup>
import { ref, computed, watch, onMounted, onUnmounted, nextTick } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import SubMenuItem from '@/components/SubMenuItem.vue'
import MessageNotification from '@/components/MessageNotification.vue'
import SubscriptionBanner from '@/components/SubscriptionBanner.vue'
import LanguageSwitcher from '@/components/LanguageSwitcher.vue'
import ListEditorOutlet from './ListEditorOutlet.vue'
import i18n from '@/i18n'
import { useUserStore } from '@/stores/user'
import { usePermissionStore } from '@/stores/permission'
import { usersApi } from '@/api/users'
import { useOnboarding, resolveRoutePattern } from '@/composables/useOnboarding'
import { Warning, Bell, Menu, SwitchButton, Fold, Expand, QuestionFilled, Refresh, Compass, Guide } from '@element-plus/icons-vue'
import { resolveRouteIcon } from '@/utils/iconMap'
import { getMenuActionKey, getMenuLanding, getNavigationPath } from '@/utils/menuNavigation'
void Bell; void Warning; void Menu; void SwitchButton; void Fold; void Expand; void Refresh; void Compass; void Guide

const { startGlobalTour, startModuleTour, startPageTour, getPageTourState, destroyPageTour, destroyModuleTour, destroy: destroyTour, isTourActive, isPageSeen } = useOnboarding()

const route = useRoute()
const router = useRouter()
const hideChrome = computed(() => route.meta?.hideLayout === true)
const userStore = useUserStore()
const permissionStore = usePermissionStore()
const t = i18n.global.t

const integrationFinderOpen = ref(false)
const integrationFinderRoutes = [
  { path: '/llmRouting/list', grantPath: '/llmRouting/list', labelKey: 'navigationGuide.integrationFinder.model' },
  { path: '/channels/adapters', grantPath: '/channels/accounts', labelKey: 'navigationGuide.integrationFinder.platform' },
  { path: '/channels/identify-codes', grantPath: '/channels/identify-codes', labelKey: 'navigationGuide.integrationFinder.extension' },
  { path: '/knowledge/tokens', grantPath: '/knowledge/tokens', labelKey: 'navigationGuide.integrationFinder.knowledgePush' },
  { path: '/knowledge/external', grantPath: '/knowledge/external', labelKey: 'navigationGuide.integrationFinder.knowledgePull' },
  { path: '/knowledge/openapi', grantPath: '/knowledge/openapi', labelKey: 'navigationGuide.integrationFinder.knowledgeApi' },
  { path: '/aiAgent/integrations', grantPath: '/aiAgent/integrations', labelKey: 'navigationGuide.integrationFinder.agentTools' },
  { path: '/mcp/credentials', grantPath: '/mcp/credentials', labelKey: 'navigationGuide.integrationFinder.mcp' },
  { path: '/integration/list', grantPath: '/integration/list', labelKey: 'navigationGuide.integrationFinder.callbacks' }
]
const integrationFinderEntries = computed(() => {
  if (!userStore.isLoggedIn || !permissionStore.menusLoaded || permissionStore.menusLoadError) return []
  return integrationFinderRoutes.filter(entry => {
    const resolved = router.resolve(entry.path)
    const matchedRoute = resolved.matched.at(-1)
    if (!matchedRoute || matchedRoute.path !== entry.path) return false
    if (!permissionStore.hasGrantedMenuPath(entry.grantPath)) return false
    return !resolved.meta.requiresAdmin || permissionStore.isAdmin
  })
})
watch(integrationFinderEntries, (entries) => {
  if (integrationFinderOpen.value && !entries.length) integrationFinderOpen.value = false
})

const unreadCount = ref(0)
let unreadTimer = null
import { notificationApi } from '@/api/notification'
const loadUnreadCount = async () => {
  if (!userStore.isLoggedIn) return
  try {
    const res = await notificationApi.unreadCount()
    const data = res?.data || res
    unreadCount.value = Number(data?.count || 0)
  } catch {
    return
  }
}
const geoAlertCount = ref(0)
const canShowGeoAlerts = computed(() => userStore.isLoggedIn && !hideChrome.value && permissionStore.hasGrantedMenuPath('/geo-tools/alerts'))
import { getGeoAlertsUnreadCount } from '@/api/geoAlert'
watch(canShowGeoAlerts, (visible, _, onCleanup) => {
  geoAlertCount.value = 0
  if (!visible) return
  let stale = false
  const loadGeoAlertCount = async () => {
    try {
      const res = await getGeoAlertsUnreadCount()
      const data = res?.data || res
      if (!stale) geoAlertCount.value = Number(data?.count || 0)
    } catch {
      return
    }
  }
  loadGeoAlertCount()
  const timer = setInterval(() => {
    if (document.visibilityState === 'visible') loadGeoAlertCount()
  }, 60000)
  onCleanup(() => {
    stale = true
    clearInterval(timer)
  })
}, { immediate: true })
const SIDEBAR_COLLAPSED_KEY = 'hivemtk_sidebar_collapsed'
const readSidebarCollapsed = () => {
  try {
    return localStorage.getItem(SIDEBAR_COLLAPSED_KEY) === '1'
  } catch {
    return false
  }
}
const sidebarCollapsed = ref(readSidebarCollapsed())
const sidebarMenu = ref(null)
const persistSidebarCollapsed = () => {
  try {
    localStorage.setItem(SIDEBAR_COLLAPSED_KEY, sidebarCollapsed.value ? '1' : '0')
  } catch {
    return
  }
}

const navigationTrail = computed(() => permissionStore.getNavigationTrail(route))
const currentTopMenu = computed(() => navigationTrail.value[0])
const activeTopMenu = computed(() => currentTopMenu.value?.key || '')
const activeSubMenu = computed(() => navigationTrail.value.at(-1)?.path || '')

watch(activeTopMenu, () => destroyModuleTour())

const breadcrumb = computed(() => {
  const activeNode = navigationTrail.value.at(-1)
  const navigationPath = getNavigationPath(route)
  const equivalentPaths = [
    activeNode?.path,
    ...(activeNode?.connectorPaths || []),
    ...(activeNode?.channelPaths || [])
  ].filter(Boolean)
  const onChildPage = activeNode && !equivalentPaths.includes(navigationPath)
  const crumbs = navigationTrail.value.map((node, index, trail) => ({
    key: node.key,
    label: t('menu.' + node.key),
    to: onChildPage && index === trail.length - 1 ? node.path : undefined
  }))
  if (onChildPage) {
    const actionKey = getMenuActionKey(route)
    const labelKey = actionKey ? 'menu.' + actionKey : route.meta.breadcrumbKey || route.meta.title || '详情'
    crumbs.push({ key: 'current-page', label: t(labelKey) })
  }
  return crumbs
})

watch([sidebarMenu, navigationTrail, sidebarCollapsed], async ([menu, trail, collapsed], _, onCleanup) => {
  const groups = trail.slice(1, -1).filter(group => group.children?.length > 1)
  if (!menu || collapsed || groups.length === 0) return
  let stale = false
  onCleanup(() => { stale = true })
  await nextTick()
  if (stale || menu !== sidebarMenu.value) return
  for (const group of groups) menu.open(group.key || group.path)
}, { flush: 'post' })

let pageTourTimer = null
const PAGE_TOUR_WAIT_MS = 5000
const PAGE_TOUR_POLL_MS = 150

const stopPageTour = () => {
  if (pageTourTimer) {
    clearTimeout(pageTourTimer)
    pageTourTimer = null
  }
}

const schedulePageTour = async (pattern) => {
  if (!pattern) return
  stopPageTour()
  destroyPageTour()
  await nextTick()
  const deadline = Date.now() + PAGE_TOUR_WAIT_MS
  const tick = () => {
    if (isPageSeen(pattern)) return
    if (isTourActive()) {
      pageTourTimer = setTimeout(tick, PAGE_TOUR_POLL_MS)
      return
    }
    const state = getPageTourState(pattern)
    if (state === 'missing-config' || state === 'already-seen') return
    const started = startPageTour(pattern)
    if (started) return
    if (Date.now() < deadline) {
      pageTourTimer = setTimeout(tick, PAGE_TOUR_POLL_MS)
    }
  }
  tick()
}

watch(
  () => [route.path, route.matched],
  () => {
    schedulePageTour(resolveRoutePattern(route.matched))
  },
  { immediate: true }
)

onUnmounted(() => {
  stopPageTour()
  destroyTour()
})

const handleTopMenuSelect = (key) => {
  const path = getMenuLanding(permissionStore.navigationMenus.find(item => item.key === key))
  if (path) router.push(path)
}

const handleSubMenuSelect = (path) => {
  router.push(path)
}

const toggleSidebar = () => {
  sidebarCollapsed.value = !sidebarCollapsed.value
  persistSidebarCollapsed()
}

const handleUserCommand = (command) => {
  switch (command) {
    case 'profile':
      router.push({ name: 'Profile' })
      break
    case 'help-center':
      router.push({ name: 'HelpCenter' })
      break
    case 'global-tour':
      startGlobalTour()
      break
    case 'module-tour':
      if (!startModuleTour(activeTopMenu.value)) {
        ElMessage.info(t('navigationGuide.moduleUnavailable'))
      }
      break
    case 'page-tour':
      if (!startPageTour(resolveRoutePattern(route.matched), true)) {
        ElMessage.info(t('layout.pageTourUnavailable'))
      }
      break
    case 'logout':
        usersApi.logout().catch(() => {})
        userStore.logout()
        permissionStore.resetMenus()
        ElMessage.success('已退出登录')
        router.replace('/login')
        break
  }
}

const handleLogin = () => {
  router.push('/login')
}

onMounted(async () => {
  try {
    const { updateRequestConfig } = await import('@/utils/request')
    await updateRequestConfig()
  } catch (error) {
    console.error('初始化请求配置失败:', error)
  }
  if (userStore.isLoggedIn) permissionStore.ensureMenus().catch(() => {})

  loadUnreadCount()
  unreadTimer = setInterval(loadUnreadCount, 30000)
})

watch(() => userStore.isLoggedIn, (loggedIn) => {
  if (loggedIn) permissionStore.ensureMenus().catch(() => {})
})

onUnmounted(() => {
  if (unreadTimer) { clearInterval(unreadTimer); unreadTimer = null }
})
</script>

<style lang="scss" scoped>
.app-shell {
  height: 100vh;
  background: $bg-color-page;
}

.app-header {
  height: 64px;
  background: $bg-color;
  border-bottom: 1px solid $border-base;
  box-shadow: 0 1px 3px rgba(15, 23, 42, 0.04);
  display: flex;
  align-items: center;
  padding: 0 20px;
  position: relative;
  z-index: 10;
}
.brand {
  display: flex;
  align-items: center;
  gap: $spacing-md;
  margin-right: $spacing-lg;
}
.brand-mark {
  width: 30px;
  height: 30px;
  border-radius: $border-radius-base;
  background: linear-gradient(135deg, $primary-color 0%, $primary-color 100%);
  box-shadow: 0 4px 12px rgba(79, 70, 229, 0.35);
  position: relative;
  flex-shrink: 0;
}
.brand-mark::after {
  content: '';
  position: absolute;
  inset: 7px;
  border: 2px solid rgba(255, 255, 255, 0.92);
  border-radius: $border-radius-small;
  border-bottom-color: transparent;
  border-left-color: transparent;
}
.brand-text {
  font-size: $font-size-medium;
  font-weight: 700;
  color: $text-primary;
  letter-spacing: 0.3px;
  white-space: nowrap;
}
.top-menu {
  flex: 1;
  min-width: 0;
  border-bottom: none;
  background: transparent;
  overflow-x: auto;
  overflow-y: hidden;
  scrollbar-width: thin;
}
.top-menu::-webkit-scrollbar { height: 4px; }
.top-menu::-webkit-scrollbar-thumb { background: $border-base; border-radius: 2px; }
.top-menu .el-menu-item {
  flex-shrink: 0;
  height: 64px;
  line-height: 64px;
  border-bottom: none;
  font-weight: 500;
  color: $text-regular;
}
.top-menu .el-menu-item:hover {
  color: $primary-color;
  background: transparent;
}
.top-menu .el-menu-item.is-active {
  color: $primary-color;
  font-weight: 600;
  border-bottom: 2px solid $primary-color;
}

.notif-bell {
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  width: 38px;
  height: 38px;
  margin: $spacing-sm;
  border-radius: $border-radius-base;
  color: $text-regular;
  cursor: pointer;
  transition: background-color 0.2s ease, color 0.2s ease;
}
.notif-bell:hover {
  background: $border-extra-light;
  color: $primary-color;
}
.geo-alert-bell {
  margin-left: 0;
}

.user-area {
  flex-shrink: 0;
  display: flex;
  align-items: center;
  margin-left: $spacing-md;
}
.user-dropdown {
  display: flex;
  align-items: center;
  gap: $spacing-sm;
  cursor: pointer;
  padding: $spacing-xs 10px;
  border-radius: $border-radius-base;
  transition: background-color 0.2s ease;
}
.user-dropdown:hover {
  background: $border-extra-light;
}
.user-avatar {
  background: linear-gradient(135deg, $primary-color, $primary-color);
  font-weight: 600;
  font-size: $font-size-small;
}
.user-name {
  color: $text-primary;
  font-weight: 500;
  font-size: $font-size-base;
}
.login-button {
  display: flex;
  align-items: center;
  gap: $spacing-sm;
  color: $bg-color;
  background: $primary-color;
  cursor: pointer;
  padding: $spacing-sm 18px;
  border-radius: $border-radius-base;
  font-weight: 500;
  font-size: $font-size-base;
  margin-left: $spacing-md;
  transition: background 0.2s ease;
}
.login-button:hover {
  background: $primary-color;
}

.app-body {
  flex: 1;
  min-height: 0;
}
.app-aside {
  background: linear-gradient(180deg, $primary-color 0%, $primary-color 100%);
  border-right: none;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  transition: width 0.25s ease;
}
.aside-brand {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: $spacing-md 20px;
  color: $primary-light-3;
  font-size: $font-size-base;
  font-weight: 600;
  letter-spacing: 0.5px;
  border-bottom: 1px solid rgba(255, 255, 255, 0.07);
}
.aside-brand .el-icon {
  font-size: $font-size-large;
  color: $primary-light-2;
}
.collapse-btn {
  margin-left: auto;
  color: $primary-light-3;
}
.app-aside.is-collapsed .aside-brand {
  justify-content: center;
  padding: $spacing-md 0;
  gap: 0;
}
.app-aside.is-collapsed .collapse-btn {
  margin-left: 0;
}
.collapse-btn:hover {
  color: $bg-color;
  background: rgba(255, 255, 255, 0.06);
}
.app-aside :deep(.el-scrollbar) {
  flex: 1;
}
.app-aside :deep(.el-menu) {
  background: transparent;
  border-right: none;
  padding: $spacing-sm;
}
.app-aside :deep(.el-menu-item),
.app-aside :deep(.el-sub-menu__title) {
  color: $primary-light-3;
  border-radius: $border-radius-base;
  margin-bottom: $spacing-xs;
  height: 44px;
  line-height: 44px;
}
.app-aside :deep(.el-menu-item .el-icon),
.app-aside :deep(.el-sub-menu__title .el-icon) {
  color: $primary-light-4;
}
.app-aside :deep(.el-menu-item:hover),
.app-aside :deep(.el-sub-menu__title:hover) {
  background: rgba(255, 255, 255, 0.06);
  color: $bg-color;
}
.app-aside :deep(.el-menu-item.is-active) {
  background: rgba(99, 102, 241, 0.22);
  color: $bg-color;
  font-weight: 600;
  position: relative;
}
.app-aside :deep(.el-menu-item.is-active::before) {
  content: '';
  position: absolute;
  left: 0;
  top: 8px;
  bottom: 8px;
  width: 3px;
  border-radius: 0 3px 3px 0;
  background: $primary-light-2;
}
.app-aside :deep(.el-sub-menu.is-active > .el-sub-menu__title) {
  color: $bg-color;
}


.app-main {
  background: $bg-color-page;
  padding: 0;
  overflow-y: auto;
}
.breadcrumb-wrap {
  padding: $spacing-md 24px 0;
}
.breadcrumb-list {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 0;
  list-style: none;
  padding: 0;
  margin: 0;
  color: $text-secondary;
  font-size: 14px;
  font-weight: 500;
}
.breadcrumb-separator {
  margin-inline: 8px;
}
.breadcrumb-link {
  color: var(--el-color-primary);
  text-decoration: underline;
  text-underline-offset: 2px;
}
.breadcrumb-link:focus-visible {
  outline: 2px solid currentColor;
  outline-offset: 2px;
}
.breadcrumb-item [aria-current='page'] {
  color: $text-primary;
  font-weight: 600;
}

@media (max-width: 767px) {
  .app-header {
    height: auto;
    flex-wrap: wrap;
    padding: 0 12px;
  }

  .brand {
    flex: 1;
    min-width: 0;
    margin-right: $spacing-sm;
  }

  .brand-text {
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .top-menu {
    order: 1;
    flex-basis: 100%;
  }

  .notif-bell {
    margin: 4px;
  }

  .user-area {
    margin-left: 4px;
  }

  .user-name {
    max-width: 72px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
}

</style>
