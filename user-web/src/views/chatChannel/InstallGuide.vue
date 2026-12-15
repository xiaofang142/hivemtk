<template>
  <div class="chat-channel-install-page">
    <el-card
      class="header-card"
      shadow="never"
    >
      <div class="header-content">
        <div>
          <h2>客服 Widget 安装引导</h2>
          <p class="subtitle">
            将客服浮标嵌入到第三方网站 · 复制代码粘贴到目标网站 &lt;/body&gt; 之前
          </p>
        </div>
        <div class="header-actions">
          <el-button @click="router.push({ name: 'ChatChannelList' })">
            <el-icon><Back /></el-icon>
            {{ $t('返回') }}
          </el-button>
          <el-button
            :loading="loading"
            @click="loadChannels"
          >
            <el-icon><Refresh /></el-icon>
            {{ $t('刷新') }}
          </el-button>
        </div>
      </div>
    </el-card>

    <el-row
      v-loading="loading"
      :gutter="20"
    >
      <el-col
        :xs="24"
        :md="14"
      >
        <el-card shadow="never">
          <template #header>
            <span>第 1 步：选择渠道</span>
          </template>
          <el-alert
            v-if="loadError"
            :title="loadError"
            type="error"
            :closable="false"
          />
          <el-empty
            v-if="!loading && !loadError && channels.length === 0"
            description="暂无可用渠道，请先在 [客服渠道] 创建"
          >
            <el-button
              type="primary"
              @click="$router.push({ name: 'ChatChannelCreate' })"
            >
              前往创建
            </el-button>
          </el-empty>
          <el-radio-group
            v-if="channels.length"
            :model-value="selectedId"
            class="channel-list"
            :disabled="originSaving"
            @change="onChannelChange"
          >
            <el-radio
              v-for="ch in channels"
              :key="ch.channel_id"
              :value="ch.channel_id"
              border
              class="channel-radio"
            >
              <div class="channel-info">
                <div class="channel-name">
                  {{ ch.channel_name }}
                  <el-tag
                    v-if="ch.status === 'active'"
                    type="success"
                    size="small"
                  >
                    启用
                  </el-tag>
                  <el-tag
                    v-else
                    type="info"
                    size="small"
                  >
                    禁用
                  </el-tag>
                </div>
                <div class="channel-meta">
                  AppKey: <code>{{ ch.app_key }}</code>
                </div>
              </div>
            </el-radio>
          </el-radio-group>
          <el-alert
            v-if="selectionError"
            :title="selectionError"
            type="error"
            :closable="false"
          />
        </el-card>

        <el-card
          v-if="selected"
          shadow="never"
          class="code-card"
        >
          <template #header>
            <div class="code-header">
              <span>第 2 步：复制嵌入代码</span>
              <el-button
                link
                type="primary"
                @click="copyEmbed"
              >
                <el-icon><CopyDocument /></el-icon>
                {{ identifyCode ? '复制全部' : '复制模板' }}
              </el-button>
            </div>
          </template>
          <el-alert
            type="info"
            :closable="false"
            show-icon
            style="margin-bottom: 12px"
          >
            <span v-if="!identifyCode">{{ accountHint }}</span>
            <span v-else>将代码粘贴到目标网站 <code>&lt;/body&gt;</code> 之前。</span>
          </el-alert>
          <pre class="code-block"><code>{{ embedSnippet }}</code></pre>
        </el-card>

        <el-card
          v-if="selected"
          shadow="never"
          class="code-card"
        >
          <template #header>
            <span>第 3 步：白名单 Origin 配置</span>
          </template>
          <el-form label-width="120px">
            <el-form-item label="允许的来源">
              <el-input
                v-model="originInput"
                type="textarea"
                :rows="4"
                placeholder="每行一个 origin，例如：https://www.example.com"
              />
            </el-form-item>
            <el-form-item>
              <el-button
                type="primary"
                :loading="originSaving"
                @click="onSaveOrigins"
              >
                保存白名单
              </el-button>
              <el-button @click="originInput = originsToText(selected?.allowed_origins)">
                重置
              </el-button>
              <span class="hint">只有白名单内的来源才能加载 Widget，防滥用</span>
            </el-form-item>
          </el-form>
        </el-card>
      </el-col>

      
      <el-col
        :xs="24"
        :md="10"
      >
        <el-card
          shadow="never"
          class="preview-card"
        >
          <template #header>
            <span>实时预览</span>
          </template>
          <div class="preview-frame">
            <div class="preview-mock-browser">
              <div class="browser-bar">
                <span class="dot dot-red" />
                <span class="dot dot-yellow" />
                <span class="dot dot-green" />
                <span class="url">https://your-website.com</span>
              </div>
              <div class="browser-content">
                <p class="mock-line">
                  您的网站内容
                </p>
                <p class="mock-line">
                  访客在此浏览...
                </p>
                <p class="mock-line">
                  点击{{ selected?.widget_position === 'bottom-left' ? '左' : '右' }}下角浮标预览
                </p>
                
                <div
                  v-if="selected"
                  class="widget-button"
                  role="button"
                  tabindex="0"
                  aria-label="切换客服挂件预览"
                  :class="['pos-' + (selected.widget_position || 'bottom-right')]"
                  :style="{ backgroundColor: selected.widget_color || '#4F46E5' }"
                  @click="previewOpen = !previewOpen"
                  @keydown.enter.prevent="previewOpen = !previewOpen"
                  @keydown.space.prevent="previewOpen = !previewOpen"
                >
                  <el-icon :size="24">
                    <ChatDotRound />
                  </el-icon>
                </div>
                
                <div
                  v-if="previewOpen && selected"
                  class="widget-window"
                  :class="['pos-' + (selected.widget_position || 'bottom-right')]"
                >
                  <div
                    class="window-header"
                    :style="{ backgroundColor: selected.widget_color || '#4F46E5' }"
                  >
                    <span>{{ selected.widget_title || '在线客服' }}</span>
                    <button
                      class="close-btn"
                      type="button"
                      aria-label="关闭预览"
                      @click="previewOpen = false"
                    >
                      <el-icon><Close /></el-icon>
                    </button>
                  </div>
                  <div class="window-body">
                    <p>{{ selected.welcome_message || '您好，请问有什么可以帮您？' }}</p>
                  </div>
                  <div class="window-input">
                    <el-input
                      v-model="previewInput"
                      placeholder="输入消息..."
                      size="small"
                    />
                  </div>
                </div>
              </div>
            </div>
          </div>
        </el-card>

        <el-card
          shadow="never"
          class="test-card"
        >
          <template #header>
            <span>第 4 步：测试连接</span>
          </template>
          <el-button
            type="primary"
            :loading="testing"
            :disabled="!identifyCode || loading || !selected?.app_key || selected.status !== 'active'"
            @click="onTestConnection"
          >
            <el-icon><Connection /></el-icon>
            测试 API 连通性
          </el-button>
          <p v-if="!selected || !identifyCode || selected.status !== 'active'">
            {{ !selected ? '请先选择可用渠道' : selected.status !== 'active' ? '渠道已禁用' : accountHint }}
          </p>
          <div
            v-if="testResult"
            class="test-result"
            :class="{ ok: testResult.ok, fail: !testResult.ok }"
          >
            <el-icon><CircleCheck v-if="testResult.ok" /><CircleClose v-else /></el-icon>
            <span>{{ testResult.message }}</span>
          </div>
        </el-card>
      </el-col>
    </el-row>
  </div>
</template>

<script setup>
import i18n from '@/i18n'

import { ref, computed, onMounted, onUnmounted, watch } from 'vue'
import { useRouter, useRoute } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  Back, Refresh, CopyDocument, ChatDotRound, Close,
  Connection, CircleCheck, CircleClose
} from '@element-plus/icons-vue'
import { listChannels, getChannel, updateChannel, getPublicChannelInfo } from '@/api/chatChannel'
import channelAccountApi from '@/api/channelAccount'
import { copyToClipboard } from '@/utils/clipboard'
import { widgetScript } from './widgetScript'

const router = useRouter()
const route = useRoute()

const loading = ref(false)
const channels = ref([])
const selectedId = ref('')
const selected = ref(null)
const identifyCode = ref('')
const accountHint = ref('')
const loadError = ref('')
const selectionError = ref('')
let listRevision = 0
let selectionRevision = 0

const originsToText = (v) =>
  Array.isArray(v) ? v.join('\n') : String(v || '').split(',').map(s => s.trim()).filter(Boolean).join('\n');
const originInput = ref('')
const originSaving = ref(false)
const previewOpen = ref(false)
const previewInput = ref('')
const testing = ref(false)
const testResult = ref(null)

const embedSnippet = computed(() => widgetScript(selected.value, identifyCode.value))

const clearSelection = () => {
  selectionRevision += 1
  selected.value = null
  selectedId.value = ''
  selectionError.value = ''
  identifyCode.value = ''
  accountHint.value = ''
  originInput.value = ''
  previewOpen.value = false
  previewInput.value = ''
  testing.value = false
  testResult.value = null
}

const loadChannels = async () => {
  const revision = ++listRevision
  clearSelection()
  channels.value = []
  loadError.value = ''
  loading.value = true
  try {
    const res = await listChannels({ page: 1, page_size: 100 })
    if (revision !== listRevision) return
    if (!Array.isArray(res?.list)) throw new Error(i18n.global.t('加载失败'))
    channels.value = res.list
    const channelId = route.params.id || channels.value[0]?.channel_id
    if (channelId) await loadSelection(channelId)
  } catch (err) {
    if (revision === listRevision) loadError.value = err?.message || i18n.global.t('加载失败')
  } finally {
    if (revision === listRevision) loading.value = false
  }
}

const onChannelChange = channelId => router.replace({ name: 'ChatChannelInstallGuide', params: { id: channelId }, query: route.query })

const loadSelection = async (channelId) => {
  clearSelection()
  if (!channelId) return
  const revision = selectionRevision
  selectedId.value = channelId
  try {
    const channel = await getChannel(channelId)
    if (revision !== selectionRevision) return
    if (!channel?.channel_id || ![channel.channel_id, String(channel.id)].includes(channelId)) throw new Error('渠道详情与地址不匹配')
    if (!channels.value.some(row => row.channel_id === channel.channel_id)) channels.value = [channel, ...channels.value]
    selectedId.value = channel.channel_id
    selected.value = channel
    originInput.value = originsToText(channel.allowed_origins)
    accountHint.value = '请先确认渠道已关联网页客服账号，再用该账号识别码替换模板占位符。'
    if (!channel.linked_account_id) return
    try {
      const account = await channelAccountApi.getAccount(channel.linked_account_id)
      if (revision !== selectionRevision) return
      if (account?.id === channel.linked_account_id && account.status === 1 && account.identify_code) {
        identifyCode.value = account.identify_code
      } else {
        accountHint.value = '请检查关联渠道账号是否启用并配置了识别码。'
      }
    } catch {
      if (revision === selectionRevision) accountHint.value = '关联账号加载失败，请刷新后重试。'
    }
  } catch (err) {
    if (revision !== selectionRevision) return
    selectedId.value = ''
    selectionError.value = err?.message || i18n.global.t('加载失败')
  }
}

const copyEmbed = async () => {
  if (!embedSnippet.value) return
  if (await copyToClipboard(embedSnippet.value)) {
    ElMessage.success(i18n.global.t('已复制到剪贴板'))
  } else {
    ElMessage.error(i18n.global.t('复制失败，请手动复制'))
  }
}

const onSaveOrigins = async () => {
  if (!selected.value || originSaving.value) return
  const revision = selectionRevision
  const channelId = selected.value.channel_id
  const origins = originInput.value
    .split('\n')
    .map(s => s.trim())
    .filter(s => s.length > 0)
  try {
    await ElMessageBox.confirm(
      `将白名单更新为 ${origins.length} 个 origin？`,
      '保存白名单',
      { type: 'warning' }
    )
    if (revision !== selectionRevision) return
    originSaving.value = true
    await updateChannel(channelId, { allowed_origins: origins })
    if (revision !== selectionRevision) return
    ElMessage.success(i18n.global.t('保存成功'))
    await loadSelection(channelId)
  } catch (err) {
    if (err !== 'cancel') {
      ElMessage.error('保存失败：' + (err?.message || err))
    }
  } finally {
    originSaving.value = false
  }
}

const onTestConnection = async () => {
  if (!identifyCode.value || testing.value || !selected.value?.app_key || selected.value.status !== 'active') return
  const revision = selectionRevision
  testing.value = true
  testResult.value = null
  try {
    const resp = await getPublicChannelInfo(selected.value.app_key, identifyCode.value)
    if (revision !== selectionRevision) return
    if (resp?.channel_id === selected.value.channel_id && resp.status === 'active') {
      testResult.value = { ok: true, message: `连接成功 · ${resp.channel_name || ''}` }
    } else {
      testResult.value = { ok: false, message: i18n.global.t('连接成功但返回数据异常') }
    }
  } catch (err) {
    if (revision !== selectionRevision) return
    testResult.value = { ok: false, message: i18n.global.t('连接失败：') + (err?.message || err) }
  } finally {
    if (revision === selectionRevision) testing.value = false
  }
}

onMounted(loadChannels)
watch(() => route.params.id, id => {
  if (route.name === 'ChatChannelInstallGuide') loadSelection(id || channels.value[0]?.channel_id)
})
onUnmounted(() => {
  listRevision += 1
  selectionRevision += 1
})
</script>

<style scoped>
.chat-channel-install-page {
  padding: 0;
}
.header-card {
  margin-bottom: 16px;
}
.header-content {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
.header-content h2 {
  margin: 0 0 4px;
  font-size: 20px;
}
.subtitle {
  color: #909399;
  font-size: 13px;
  margin: 0;
}
.channel-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
  width: 100%;
}
.channel-radio {
  width: 100%;
  height: auto;
  margin-right: 0;
  padding: 12px 16px;
}
.channel-info {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.channel-name {
  font-weight: 500;
  display: flex;
  align-items: center;
  gap: 8px;
}
.channel-meta {
  font-size: 12px;
  color: #909399;
}
.channel-meta code {
  background: #f5f7fa;
  padding: 1px 6px;
  border-radius: 3px;
}
.code-card {
  margin-top: 16px;
}
.code-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
.code-block {
  background: #1e1e1e;
  color: #d4d4d4;
  padding: 16px;
  border-radius: 6px;
  font-size: 12px;
  line-height: 1.6;
  overflow-x: auto;
  font-family: 'SF Mono', Monaco, Consolas, monospace;
  max-height: 320px;
  overflow-y: auto;
}
.hint {
  margin-left: 12px;
  font-size: 12px;
  color: #909399;
}
.preview-card {
  position: sticky;
  top: 20px;
}
.preview-frame {
  border: 1px solid #ebeef5;
  border-radius: 6px;
  overflow: hidden;
}
.preview-mock-browser {
  background: #fff;
}
.browser-bar {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 8px 12px;
  background: #f5f5f5;
  border-bottom: 1px solid #ebeef5;
}
.dot {
  width: 10px;
  height: 10px;
  border-radius: 50%;
}
.dot-red { background: #ff5f57; }
.dot-yellow { background: #ffbd2e; }
.dot-green { background: #28ca42; }
.url {
  margin-left: 8px;
  flex: 1;
  background: #fff;
  padding: 4px 8px;
  border-radius: 3px;
  font-size: 12px;
  color: #606266;
}
.browser-content {
  height: 360px;
  position: relative;
  background: #fafafa;
  padding: 16px;
}
.mock-line {
  color: #c0c4cc;
  font-size: 13px;
  margin: 8px 0;
}
.widget-button {
  position: absolute;
  width: 56px;
  height: 56px;
  border-radius: 50%;
  color: #fff;
  display: flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  z-index: 10;
  box-shadow: 0 4px 12px rgba(0,0,0,0.15);
  transition: transform 0.2s;
}
.widget-button:hover {
  transform: scale(1.05);
}
.widget-button.pos-bottom-right { right: 16px; bottom: 16px; }
.widget-button.pos-bottom-left { left: 16px; bottom: 16px; }
.widget-window {
  position: absolute;
  width: min(300px, calc(100% - 32px));
  height: calc(100% - 96px);
  background: #fff;
  border-radius: 8px;
  box-shadow: 0 4px 20px rgba(0,0,0,0.15);
  display: flex;
  flex-direction: column;
  overflow: hidden;
  z-index: 11;
}
.widget-window.pos-bottom-right { right: 16px; bottom: 80px; }
.widget-window.pos-bottom-left { left: 16px; bottom: 80px; }
.window-header {
  color: #fff;
  padding: 12px;
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 14px;
}
.close-btn {
  border: 0;
  color: inherit;
  background: transparent;
  cursor: pointer;
}
.window-body {
  flex: 1;
  padding: 12px;
  overflow-y: auto;
  font-size: 13px;
  color: #606266;
}
.window-input {
  padding: 8px;
  border-top: 1px solid #ebeef5;
}
.test-card {
  margin-top: 16px;
}
.test-result {
  margin-top: 12px;
  padding: 12px;
  border-radius: 6px;
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
}
.test-result.ok {
  background: #f0f9ff;
  color: #10B981;
}
.test-result.fail {
  background: #fef0f0;
  color: #EF4444;
}
</style>
