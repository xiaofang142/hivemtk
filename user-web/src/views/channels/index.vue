<template>
  <section
    class="channels-module"
    data-testid="channels-module"
  >
    <header class="channels-heading">
      <h1>{{ t('channels.title') }}</h1>
      <p>{{ t('channels.description') }}</p>
      <p class="channels-service-note">
        {{ t('channels.serviceNote') }}
      </p>
    </header>
    <nav
      v-if="flowSteps.length > 1"
      class="channels-flow"
      data-testid="channels-flow-guide"
      :aria-label="t('channelAccess.flowTitle')"
    >
      <span class="channels-flow-title">{{ t('channelAccess.flowTitle') }}</span>
      <ol class="channels-flow-steps">
        <li
          v-for="(step, index) in flowSteps"
          :key="step.key"
          class="channels-flow-item"
          :class="{ 'is-active': flowActive === index }"
          :data-testid="`channels-flow-${step.key}`"
        >
          <button
            type="button"
            class="channels-flow-step"
            @click="openTab(step.path)"
          >
            <span class="channels-flow-index">{{ index + 1 }}</span>
            <span class="channels-flow-copy">
              <strong>{{ step.title }}</strong>
              <span>{{ step.description }}</span>
            </span>
          </button>
        </li>
      </ol>
    </nav>
    <!-- T08 左右分栏：左侧为渠道模块导航（渠道/账号/识别码），右侧为对应内容表格。
         内容组件放进 el-tabs 默认插槽，才会落入 .el-tabs__content 出现在右栏。 -->
    <el-tabs
      :model-value="route.path"
      tab-position="left"
      data-testid="channels-tabs"
      @tab-change="openTab"
    >
      <el-tab-pane
        v-for="tab in visibleTabs"
        :key="tab.path"
        :name="tab.path"
        :label="t(tab.label)"
      />
      <component
        :is="activeTab.component"
        v-if="activeTab"
        :key="activeTab.path"
        v-bind="activeTabProps"
        @focus-consumed="clearFocusQuery"
      />
    </el-tabs>
  </section>
</template>

<script setup>
import { computed, markRaw } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { usePermissionStore } from '@/stores/permission'
import ChannelManage from './channel-manage.vue'
import ChannelAccess from './ChannelAccess.vue'
import AdapterAccountManage from './adapter-account-manage.vue'
import AccountManage from './account-manage.vue'
import IdentifyCodeManage from './identify-code-manage.vue'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const permission = usePermissionStore()
const tabs = [
  { path: '/channels/access', grantPath: '/channels/accounts', adminOnly: true, label: 'channels.accessConfig', component: markRaw(ChannelAccess) },
  { path: '/channels/adapters', grantPath: '/channels/accounts', adminOnly: true, label: 'adapterAccounts.tab', component: markRaw(AdapterAccountManage) },
  { path: '/channels/manage', label: 'channels.catalog', component: markRaw(ChannelManage) },
  { path: '/channels/accounts', label: 'channels.accounts', component: markRaw(AccountManage) },
  { path: '/channels/identify-codes', label: 'channels.identifyCodes', component: markRaw(IdentifyCodeManage) }
]
const visibleTabs = computed(() => tabs.filter(tab => (!tab.adminOnly || permission.isAdmin) && permission.hasGrantedMenuPath(tab.grantPath || tab.path)))
const flowSteps = computed(() => {
  const hasVisibleTab = path => visibleTabs.value.some(tab => tab.path === path)
  const steps = []
  if (hasVisibleTab('/channels/adapters')) {
    steps.push({ key: 'apps', path: '/channels/adapters', title: t('channelAccess.flowAppTitle'), description: t('channelAccess.flowAppDescription') })
  }
  if (hasVisibleTab('/channels/accounts')) {
    steps.push({ key: 'accounts', path: '/channels/accounts', title: t('channelAccess.flowAccountTitle'), description: t('channelAccess.flowAccountDescription') })
  }
  if (hasVisibleTab('/channels/identify-codes')) {
    steps.push({ key: 'codes', path: '/channels/identify-codes', title: t('channelAccess.flowCodeTitle'), description: t('channelAccess.flowCodeDescription') })
  }
  return steps
})
const flowActive = computed(() => flowSteps.value.findIndex(step => step.path === route.path))
// 页面内容仍由原路由守卫授权；投影菜单不参与扩大权限。
const activeTab = computed(() => visibleTabs.value.find(tab => tab.path === route.path))
const acceptedSources = new Set(['access', 'adapters', 'users', 'agents'])
function queryToken(value) {
  return typeof value === 'string' ? value.trim() : ''
}
function validGroupCode(value) {
  const groupCode = queryToken(value).toLowerCase()
  return /^[a-z0-9][a-z0-9_-]{0,63}$/.test(groupCode) ? groupCode : ''
}
function validNumericID(value) {
  const id = queryToken(value)
  return /^[1-9]\d*$/.test(id) && Number.isSafeInteger(Number(id)) ? id : ''
}
const activeTabProps = computed(() => {
  if (activeTab.value?.path === '/channels/adapters') {
    const initialGroupCode = validGroupCode(route.query.group_code)
    return initialGroupCode ? { initialGroupCode } : {}
  }
  if (activeTab.value?.path !== '/channels/accounts') return {}

  const source = queryToken(route.query.source)
  const props = {}
  const focusAccountId = validNumericID(route.query.channel_account_id)
  const initialGroupCode = validGroupCode(route.query.group_code)
  const suggestedOwnerId = validNumericID(route.query.owner_user_id)
  const suggestedReplyAgentId = validNumericID(route.query.reply_agent_id)
  if (focusAccountId) props.focusAccountId = focusAccountId
  if (initialGroupCode) props.initialGroupCode = initialGroupCode
  if (acceptedSources.has(source)) props.entrySource = source
  if (suggestedOwnerId) props.suggestedOwnerId = suggestedOwnerId
  if (suggestedReplyAgentId) props.suggestedReplyAgentId = suggestedReplyAgentId
  return props
})
function openTab(path) {
  if (path === route.path || !visibleTabs.value.some(tab => tab.path === path)) return
  const groupCode = validGroupCode(route.query.group_code)
  const currentSource = queryToken(route.query.source)
  const query = {}
  if (groupCode && (path === '/channels/accounts' || path === '/channels/adapters')) query.group_code = groupCode
  if (path === '/channels/accounts' && route.path === '/channels/adapters') query.source = 'adapters'
  else if (path === '/channels/accounts' && route.path === '/channels/access') query.source = 'access'
  else if (path === '/channels/accounts' && acceptedSources.has(currentSource)) query.source = currentSource
  else if (path === '/channels/adapters' && acceptedSources.has(currentSource)) query.source = currentSource
  router.push({ path, query })
}
function clearFocusQuery() {
  if (route.query.channel_account_id === undefined) return
  const nextQuery = { ...route.query }
  delete nextQuery.channel_account_id
  const resolved = router.resolve({ path: route.path, query: nextQuery })
  window.history.replaceState({ ...(window.history.state || {}), current: resolved.fullPath }, '', resolved.href)
}
</script>

<style scoped>
.channels-heading h1 { margin: 0 0 8px; font-size: 24px; font-weight: 600; }
.channels-heading p { margin: 0 0 8px; line-height: 1.6; color: var(--el-text-color-regular); }
.channels-heading .channels-service-note { color: var(--el-text-color-secondary); font-size: 13px; }
.channels-module { min-width: 0; }

.channels-flow {
  margin: 0 0 16px;
  padding: 12px 14px;
  border: 1px solid var(--el-border-color-light);
  border-radius: 6px;
  background: var(--el-fill-color-extra-light);
}
.channels-flow-title { display: block; margin-bottom: 10px; font-size: 13px; font-weight: 600; color: var(--el-text-color-primary); }
.channels-flow-steps { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 10px; margin: 0; padding: 0; list-style: none; }
.channels-flow-item { min-width: 0; }
.channels-flow-step { display: flex; align-items: flex-start; gap: 8px; width: 100%; height: 100%; min-width: 0; padding: 10px; border: 1px solid var(--el-border-color-lighter); border-radius: 6px; background: var(--el-bg-color); color: var(--el-text-color-regular); font: inherit; text-align: left; cursor: pointer; }
.channels-flow-step:hover { border-color: var(--el-color-primary-light-7); }
.channels-flow-step:focus-visible { outline: 2px solid var(--el-color-primary); outline-offset: 2px; }
.channels-flow-item.is-active .channels-flow-step { border-color: var(--el-color-primary-light-5); background: var(--el-color-primary-light-9); }
.channels-flow-index { display: inline-flex; flex: 0 0 22px; align-items: center; justify-content: center; width: 22px; height: 22px; border-radius: 50%; background: var(--el-fill-color-darker); color: var(--el-text-color-primary); font-size: 12px; font-weight: 600; }
.channels-flow-item.is-active .channels-flow-index { background: var(--el-color-primary); color: #fff; }
.channels-flow-copy { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
.channels-flow-copy strong { font-size: 13px; color: var(--el-text-color-primary); }
.channels-flow-copy span { font-size: 12px; line-height: 1.5; color: var(--el-text-color-secondary); }

/* T08 左右分栏：左栏固定 200px（与 customer360/List.vue 的 350px 固定左栏同口径），
   右栏 flex:1 + min-width:0，避免宽表格把布局撑破。窄屏回退为上下布局。 */
.channels-module :deep(.el-tabs--left) { display: flex; align-items: stretch; }
.channels-module :deep(.el-tabs__header.is-left) {
  flex: 0 0 200px;
  width: 200px;
  margin-right: 0;
  border-right: 1px solid var(--el-border-color-light);
}
.channels-module :deep(.el-tabs__nav-wrap.is-left) { height: 100%; }
.channels-module :deep(.el-tabs__item.is-left) { height: 44px; line-height: 44px; text-align: left; }
.channels-module :deep(.el-tabs__content) { flex: 1; min-width: 0; padding-left: 20px; }

@media (max-width: 900px) {
  .channels-flow-steps { grid-template-columns: 1fr; }
  .channels-module :deep(.el-tabs--left) { display: block; }
  .channels-module :deep(.el-tabs__header.is-left) {
    width: auto;
    flex-basis: auto;
    margin-bottom: 12px;
    border-right: 0;
  }
  .channels-module :deep(.el-tabs__content) { padding-left: 0; }
}
</style>
