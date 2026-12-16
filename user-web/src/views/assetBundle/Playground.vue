<template>
  <div class="playground">
    <el-card
      class="header-card"
      shadow="never"
    >
      <el-row :gutter="20">
        <el-col :span="6">
          <el-form-item
            label="资产 ID"
            label-width="80px"
          >
            <el-input
              v-model="bundle.asset_id"
              placeholder="hive_sales_vape_cn_001"
              :disabled="isEdit"
            />
          </el-form-item>
        </el-col>
        <el-col :span="6">
          <el-form-item
            label="资产包名称"
            label-width="90px"
          >
            <el-input
              v-model="bundle.title"
              placeholder="销冠话术包名称"
            />
          </el-form-item>
        </el-col>
        <el-col :span="4">
          <el-form-item
            label="版本"
            label-width="60px"
          >
            <el-input
              v-model="bundle.version"
              placeholder="1.0.0"
            />
          </el-form-item>
        </el-col>
        <el-col :span="4">
          <el-form-item
            label="行业"
            label-width="60px"
          >
            <el-input
              v-model="bundle.industry"
              placeholder="跨境电商"
            />
          </el-form-item>
        </el-col>
        <el-col :span="4">
          <div class="header-actions">
            <el-button
              type="primary"
              :loading="saving"
              :disabled="loadFailed"
              @click="handleSave"
            >
              💾 保存
            </el-button>
            <el-button
              v-if="bundle.id && !loadFailed"
              type="success"
              @click="handlePublish"
            >
              🚀 发布
            </el-button>
          </div>
        </el-col>
      </el-row>
    </el-card>

    <el-alert
      v-if="loadFailed"
      type="error"
      :closable="false"
      show-icon
      class="mb-3"
      :title="$t('assetBundlePage.notFoundTitle')"
      :description="$t('assetBundlePage.notFoundDesc', { aid })"
    />

    <el-row
      :gutter="16"
      class="main-row"
    >
      <el-col :span="14">
        <el-card
          class="left-panel"
          shadow="never"
        >
          <template #header>
            <div class="panel-header">
              <span>📝 左栏：OpenAI 协议标准的消息链流式编排区</span>
              <el-button
                type="primary"
                size="small"
                @click="addMessage('user')"
              >
                ➕ 添加 Few-Shot 对
              </el-button>
            </div>
          </template>

          <div class="messages-list">
            <div
              v-for="(msg, idx) in bundle.messages"
              :key="idx"
              class="message-card"
              :class="'role-' + msg.role"
            >
              <div class="message-header">
                <el-tag
                  :type="roleTagType(msg.role)"
                  size="small"
                >
                  {{ roleLabel(msg.role) }}
                </el-tag>
                <span
                  v-if="idx === 0 && msg.role === 'system'"
                  class="hint"
                >（固化首项，商城的灵魂核心）</span>
                <span
                  v-else-if="msg.role === 'user'"
                  class="hint"
                >（Few-Shot 用户示例）</span>
                <span
                  v-else-if="msg.role === 'assistant'"
                  class="hint"
                >（Few-Shot AI 回复）</span>
                <div class="message-actions">
                  <el-button
                    v-if="idx > 1"
                    size="small"
                    link
                    @click="moveUp(idx)"
                  >
                    ↑
                  </el-button>
                  <el-button
                    v-if="idx > 0 && idx < bundle.messages.length - 1"
                    size="small"
                    link
                    @click="moveDown(idx)"
                  >
                    ↓
                  </el-button>
                  <el-button
                    v-if="idx > 0"
                    size="small"
                    type="danger"
                    link
                    @click="removeMessage(idx)"
                  >
                    删除
                  </el-button>
                </div>
              </div>
              <el-input
                v-model="msg.content"
                type="textarea"
                :rows="idx === 0 ? 10 : 4"
                :placeholder="rolePlaceholder(msg.role)"
                class="message-textarea"
              />
            </div>
          </div>

          <div class="add-pair-row">
            <el-button @click="addMessage('user')">
              ➕ 添加 user Few-Shot
            </el-button>
            <el-button @click="addMessage('assistant')">
              ➕ 添加 assistant Few-Shot
            </el-button>
            <el-button @click="addMessage('system')">
              ➕ 添加 system 指令
            </el-button>
          </div>
        </el-card>
      </el-col>

      
      <el-col :span="10">
        <el-card
          class="right-panel"
          shadow="never"
        >
          <template #header>
            <div class="panel-header">
              <span>🧪 右栏：本地模型沙箱内测与上架</span>
            </div>
          </template>

          
          <div class="config-section">
            <div class="section-title">
              ⚙️ 调试基座配置
            </div>
            <el-form
              label-width="120px"
              size="small"
            >
              <el-form-item label="模型">
                <el-select
                  v-model="sandbox.model"
                  filterable
                  placeholder="选择模型与推理配置中的模型"
                  style="width: 100%"
                >
                  <el-option
                    v-for="item in sandboxModelOptions"
                    :key="item.value"
                    :label="item.label"
                    :value="item.value"
                    :disabled="item.disabled"
                  />
                </el-select>
                <div class="model-config-hint">
                  模型统一在「<a href="#/llmRouting/list">模型与推理配置</a>」管理
                </div>
              </el-form-item>
              <el-form-item label="测试推理温度">
                <el-slider
                  v-model="sandbox.temperature"
                  :min="0"
                  :max="1"
                  :step="0.1"
                  show-input
                />
              </el-form-item>
              <el-form-item label="最大 tokens">
                <el-input-number
                  v-model="sandbox.maxTokens"
                  :min="128"
                  :max="8192"
                  :step="128"
                />
              </el-form-item>
            </el-form>
          </div>

          
          <div class="chat-section">
            <div class="section-title">
              🖥️ 沙箱实时多轮对话模拟
            </div>
            <div
              ref="chatHistoryRef"
              class="chat-history"
            >
              <div
                v-for="(m, i) in sandbox.history"
                :key="i"
                class="chat-msg"
                :class="'chat-' + m.role"
              >
                <div class="chat-role">
                  {{ roleLabel(m.role) }}
                </div>
                <pre class="chat-content">{{ m.content }}</pre>
              </div>
              <el-empty
                v-if="!sandbox.history.length"
                description="输入测试用户消息开始模拟"
                :image-size="60"
              />
            </div>
            <div class="chat-input-row">
              <el-input
                v-model="sandbox.input"
                type="textarea"
                :rows="2"
                placeholder="输入测试用户消息，例如：发货到德国包清关吗？"
                @keydown.enter.ctrl="runSandbox"
              />
              <el-button
                type="primary"
                :loading="sandbox.running"
                @click="runSandbox"
              >
                ▶️ 运行
              </el-button>
            </div>
          </div>

          
          <div
            v-if="sandbox.lastIntent"
            class="intent-section"
          >
            <div class="section-title">
              🔍 拦截日志 JSON 预检
            </div>
            <div class="intent-status">
              <el-tag :type="sandbox.lastIntent.valid ? 'success' : 'danger'">
                {{ sandbox.lastIntent.valid ? '🟢 合法格式，成功抓取' : '🔴 非法格式' }}
              </el-tag>
              <span
                v-if="sandbox.lastIntent.intent"
                class="intent-label"
              >
                intent: <code>{{ sandbox.lastIntent.intent }}</code>
              </span>
              <span
                v-if="sandbox.lastIntent.durationMs != null"
                class="intent-label"
              >
                耗时: {{ sandbox.lastIntent.durationMs }} ms
              </span>
            </div>
            <pre class="intent-json">{{ sandbox.lastIntent.rawJSON || '(无 JSON 块)' }}</pre>
            <div
              v-if="sandbox.lastIntent.capturedData && Object.keys(sandbox.lastIntent.capturedData).length"
              class="captured-data"
            >
              <div class="section-subtitle">
                captured_data:
              </div>
              <pre>{{ JSON.stringify(sandbox.lastIntent.capturedData, null, 2) }}</pre>
            </div>
          </div>

          
          <div
            v-if="sandbox.wovenMessages && sandbox.wovenMessages.length"
            class="woven-section"
          >
            <div class="section-title">
              🧶 织布后的最终 messages 数组（{{ sandbox.wovenMessages.length }} 条）
            </div>
            <pre class="woven-preview">{{ JSON.stringify(sandbox.wovenMessages, null, 2) }}</pre>
          </div>

          
          <div class="publish-section">
            <div class="section-title">
              {{ platformEnabled ? '💰 生态上架配置' : '📦 本地发布' }}
            </div>
            <el-form
              v-if="platformEnabled"
              label-width="120px"
              size="small"
            >
              <el-form-item label="作用域">
                <el-radio-group v-model="bundle.scope">
                  <el-radio label="private">
                    私有
                  </el-radio>
                  <el-radio label="shared">
                    共享
                  </el-radio>
                  <el-radio label="official">
                    官方
                  </el-radio>
                </el-radio-group>
              </el-form-item>
            </el-form>
            <el-button
              type="primary"
              plain
              class="publish-btn"
              @click="handlePublish"
            >
              {{ platformEnabled ? '🚀 审核上架到官方蜂巢商城' : '🚀 发布到本地资产库' }}
              <span class="publish-hint">（自动序列化为标准 messages 数组）</span>
            </el-button>
            <div
              v-if="platformEnabled && bundle.id"
              class="platform-status-row"
            >
              <el-tag
                size="small"
                :type="platformStatusMeta.type"
              >
                平台审核：{{ platformStatusMeta.text }}
              </el-tag>
              <el-button
                size="small"
                text
                type="primary"
                :loading="refreshingStatus"
                @click="onRefreshPlatformStatus"
              >
                刷新审核状态
              </el-button>
            </div>
          </div>
        </el-card>
      </el-col>
    </el-row>
  </div>
</template>

<script setup>
import { ref, reactive, onMounted, computed, nextTick } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  createBundle, updateBundle, getBundleByAssetID,
  weaveBundle, publishBundle, submitToPlatform, refreshPlatformStatus, sandboxChat
} from '@/api/assetBundle'
import { LlmRoutingApi } from '@/api/llmRouting'
import { useUserStore } from '@/stores/user'
import { SystemApi } from '@/api/system'

const userStore = useUserStore()

const route = useRoute()
const router = useRouter()
const chatHistoryRef = ref(null)
const saving = ref(false)
const loadFailed = ref(false)
// 关态下后端对上架写接口回 403，入口直接不渲染；取不到就按关态处理
const platformEnabled = ref(false)

// 平台审核状态展示（v3.94.0 审核回程）：平台不回调，本地拉取平台审核结果并回显，
// 商户终于能看到 审核中/已上架/被驳回(+理由) 而不是提交后石沉大海
const PLATFORM_STATUS_META = {
  draft: { text: '未提交', type: 'info' },
  pending: { text: '审核中', type: 'warning' },
  approved: { text: '已上架', type: 'success' },
  rejected: { text: '被驳回', type: 'danger' },
  offline: { text: '已下架', type: 'info' },
}
const platformStatusMeta = computed(() => {
  const base = PLATFORM_STATUS_META[bundle.platform_status] || PLATFORM_STATUS_META.draft
  return bundle.platform_review_note
    ? { ...base, text: `${base.text}（${bundle.platform_review_note}）` }
    : base
})
const refreshingStatus = ref(false)
const onRefreshPlatformStatus = async () => {
  if (!bundle.id || refreshingStatus.value) return
  refreshingStatus.value = true
  try {
    const resp = await refreshPlatformStatus(bundle.id)
    const data = resp?.data || resp
    if (data) {
      // FA-ASSET-SUBMIT-01：synced=false = 平台实态已拿到但本地落库失败。
      // 分别展示平台实态与本地投影，提示重试对账，不报「已刷新」成功。
      if (data.synced === false) {
        bundle.platform_status = data.local_status || bundle.platform_status
        bundle.platform_review_note = data.platform_review_note || ''
        ElMessage.warning(
          `平台实态：${data.platform_status || '未知'}${data.platform_review_note ? '（' + data.platform_review_note + '）' : ''}；本地仍为：${data.local_status || '未知'}，请重试对账`,
        )
      } else {
        bundle.platform_status = data.platform_status || ''
        bundle.platform_review_note = data.platform_review_note || ''
        ElMessage.success('已刷新平台审核状态')
      }
    }
  } catch {
    // 失败原因 request.js 已统一提示
  } finally {
    refreshingStatus.value = false
  }
}

const aid = computed(() => route.params.aid || '')
const isEdit = computed(() => !!aid.value)

const bundle = reactive({
  id: null,
  asset_id: '',
  title: '',
  version: '1.0.0',
  industry: '',
  author: '',
  scope: 'private',
  status: 'draft',
  platform_status: '',
  platform_review_note: '',
  messages: [
    {
      role: 'system',
      content: '# 核心角色与销冠人设\n你是一名经过严格训练、结果导向的【王牌私域销售代表】。\n\n# 强制业务结算协议\n你必须在每一次回复的【最后】附带一个 ```json 块：\n```json\n{\n  "intent": "faq|lead_capture|human_transfer",\n  "captured_data": {}\n}\n```'
    }
  ]
});

const sandbox = reactive({
  model: '',
  temperature: 0.2,
  maxTokens: 1024,
  input: '',
  history: [],
  running: false,
  lastIntent: null,
  wovenMessages: null
});

const sandboxModels = ref([])

const sandboxModelOptions = computed(() => {
  const seen = new Set()
  const options = []
  for (const item of sandboxModels.value) {
    const value = String(item?.model || '').trim()
    if (!value || seen.has(value)) continue
    seen.add(value)
    const displayName = item.display_name ? `（${item.display_name}）` : ''
    const disabledSuffix = item.enabled === false ? '（已禁用）' : ''
    options.push({
      value,
      disabled: item.enabled === false,
      label: `${value}${displayName}${disabledSuffix}`
    })
  }
  const current = String(sandbox.model || '').trim()
  if (current && !seen.has(current)) {
    options.unshift({ value: current, disabled: true, label: `${current}（历史值）` })
  }
  return options
})

const roleLabel = (r) => ({
  system: 'system',
  user: 'user',
  assistant: 'assistant',
  tool: 'tool'
}[r] || r)

const roleTagType = (r) => ({
  system: 'danger',
  user: 'primary',
  assistant: 'success',
  tool: 'warning'
}[r] || 'info')

const rolePlaceholder = (r) => ({
  system: '系统人设 / 顶层指令 / 强制业务结算协议',
  user: '客户提问示例（Few-Shot）',
  assistant: 'AI 标准回复（含末尾 ```json 业务结算块```）',
  tool: '工具调用结果'
}[r] || '')

const addMessage = (role = 'user') => {
  bundle.messages.push({ role, content: '' })
  if (role === 'user') {
    bundle.messages.push({ role: 'assistant', content: '' });
  }
}

const removeMessage = (idx) => {
  bundle.messages.splice(idx, 1)
}

const moveUp = (idx) => {
  // 首位（固化首项 system）钉死在位置 0：任何行不得上移进 0 位
  if (idx <= 1) return
  const arr = bundle.messages
  ;[arr[idx - 1], arr[idx]] = [arr[idx], arr[idx - 1]]
}

const moveDown = (idx) => {
  const arr = bundle.messages
  // 位置 0 不得下移，避免「固化首项」被顶替导致 messages[0] 非 system
  if (idx <= 0 || idx >= arr.length - 1) return
  ;[arr[idx], arr[idx + 1]] = [arr[idx + 1], arr[idx]]
}

const loadBundle = async () => {
  if (!aid.value) return
  loadFailed.value = false
  try {
    const resp = await getBundleByAssetID(aid.value)
    const data = resp?.data || resp
    if (data) {
      bundle.id = data.id || null
      bundle.asset_id = data.asset_id || ''
      bundle.title = data.title || ''
      bundle.version = data.version || '1.0.0'
      bundle.industry = data.industry || ''
      bundle.author = data.author || ''
      bundle.scope = data.scope || 'private'
      bundle.status = data.status || 'draft'
      bundle.platform_status = data.platform_status || ''
      bundle.platform_review_note = data.platform_review_note || ''
      bundle.messages = (data.messages || []).map(m => ({ ...m }))
    }
  } catch (e) {
    // 404（aid 不存在）时旧实现只 toast 一句，页面仍是空白新建模板且保存可用，
    // 用户可能把空模板写回。这里明确置失败态并禁用保存/发布。
    loadFailed.value = true
    ElMessage.error('加载资产包失败: ' + (e?.message || e))
  }
};

const handleSave = async () => {
  if (loadFailed.value) return
  if (!bundle.asset_id) {
    ElMessage.warning('请填写资产 ID')
    return
  }
  if (!bundle.title) {
    ElMessage.warning('请填写资产包名称')
    return
  }
  if (!bundle.messages.length) {
    ElMessage.warning('请至少添加一条 message')
    return
  }
  saving.value = true
  try {
    const payload = {
      asset_id: bundle.asset_id,
      title: bundle.title,
      version: bundle.version,
      industry: bundle.industry,
      author: bundle.author || userStore.username,
      scope: bundle.scope,
      messages: bundle.messages
    }
    if (bundle.id) {
      payload.id = bundle.id
      await updateBundle(bundle.id, payload)
      ElMessage.success('更新成功')
    } else {
      const resp = await createBundle(payload)
      const data = resp?.data || resp
      if (data && data.id) {
        bundle.id = data.id
        ElMessage.success('保存成功')
        router.replace(`/asset-bundle/playground/${bundle.asset_id}`)
      } else {
        ElMessage.success('保存成功')
      }
    }
  } catch (e) {
    ElMessage.error('保存失败: ' + (e?.message || e))
  } finally {
    saving.value = false
  }
};

const handlePublish = async () => {
  if (loadFailed.value) return
  if (!bundle.id) {
    ElMessage.warning('请先保存资产包')
    return
  }
  const toPlatform = platformEnabled.value
  try {
    await ElMessageBox.confirm(
      toPlatform ? '确认发布并上架该资产包？将本地发布并提交平台审核' : '确认发布该资产包？发布后本地即可引用',
      '确认', { type: 'warning' })
    await publishBundle(bundle.id)
    bundle.status = 'active'
    if (!toPlatform) {
      ElMessage.success('本地已发布')
      return
    }
    try {
      const submitResp = await submitToPlatform(bundle.id)
      const submitData = submitResp?.data || submitResp
      // FA-ASSET-SUBMIT-01：平台动作已生效但本地投影写失败时后端回 202 synced=false，
      // 此时不能无条件把状态置成 pending 并显示成功。
      if (submitData && submitData.synced === false) {
        bundle.platform_status = submitData.platform_status || bundle.platform_status
        bundle.platform_review_note = submitData.platform_review_note || ''
        ElMessage.warning(
          `本地已发布；平台操作已生效，但本地状态同步失败（平台实态：${submitData.platform_status || '未知'}），请刷新状态对账`,
        )
      } else {
        bundle.platform_status = 'pending'
        ElMessage.success('本地已发布，并已提交平台审核上架')
      }
    } catch (e) {
      ElMessage.warning('本地已发布；提交平台审核失败：' + (e?.message || e))
    }
  } catch (e) {
    if (e !== 'cancel') {
      ElMessage.error('发布失败: ' + (e?.message || e))
    }
  }
};

const _JSON_BLOCK_RE = /```(?:json|JSON)?\s*(\{[\s\S]*?\})\s*```\s*$/;
const _BARE_JSON_RE = /(\{"intent"\s*:[^{}]*(?:\{[^{}]*\}[^{}]*)*\})\s*$/

const extractIntent = (reply) => {
  const result = { valid: false, intent: '', capturedData: {}, rawJSON: '' }
  const blockRE = /```(?:json|JSON)?\s*(\{[\s\S]*?\})\s*```\s*$/;
  let m = reply.match(blockRE)
  if (!m) {
    const bareRE = /(\{"intent"\s*:[\s\S]*?\})\s*$/;
    m = reply.match(bareRE)
  }
  if (!m) return { ...result, reply }
  const rawJSON = m[1]
  result.rawJSON = rawJSON
  try {
    const parsed = JSON.parse(rawJSON)
    result.valid = true
    result.intent = parsed.intent || ''
    result.capturedData = parsed.captured_data || {}
    const cleaned = reply.slice(0, reply.indexOf(m[0])).replace(/\n+\s*$/, '');
    return { ...result, reply: cleaned }
  } catch  {
    return { ...result, reply }
  }
};

const loadSandboxModels = async () => {
  try {
    const res = await LlmRoutingApi.getModelList({ purpose: 'agent' })
    const list = Array.isArray(res?.data) ? res.data : (Array.isArray(res?.list) ? res.list : (Array.isArray(res?.items) ? res.items : (Array.isArray(res) ? res : [])))
    sandboxModels.value = list
    if (!sandbox.model) {
      const firstEnabled = list.find((item) => item && item.enabled !== false && String(item.model || '').trim())
      if (firstEnabled) sandbox.model = String(firstEnabled.model).trim()
    }
  } catch {
    sandboxModels.value = []
  }
}

const runSandbox = async () => {
  if (!sandbox.input.trim()) {
    ElMessage.warning('请输入测试用户消息')
    return
  }
  if (!sandbox.model) {
    ElMessage.warning('请选择模型')
    return
  }
  if (!bundle.messages.length) {
    ElMessage.warning('请先编排 messages 数组')
    return
  }
  sandbox.running = true
  sandbox.lastIntent = null
  sandbox.wovenMessages = null
  const userQuery = sandbox.input
  sandbox.history.push({ role: 'user', content: userQuery })
  sandbox.input = ''

  let weaveOk = false;
  try {
    const weaveResp = await weaveBundle({
      asset_id: bundle.asset_id,
      user_query: userQuery,
      sandbox: true,
      chat_history: sandbox.history.filter(m => m.role !== 'system').map(m => ({ role: m.role, content: m.content })),
      options: {
        rag_position: 'after_fewshots',
        max_history_messages: 10,
        strip_few_shot_json: false,
        include_merchant_vars: false
      }
    })
    weaveOk = true
    const weaveData = weaveResp?.data || weaveResp
    const wovenMessages = weaveData?.messages || []
    sandbox.wovenMessages = wovenMessages

    const llmResp = await sandboxChat({
      model: sandbox.model,
      messages: wovenMessages,
      temperature: sandbox.temperature,
      max_tokens: sandbox.maxTokens
    })
    const llmData = llmResp?.data || llmResp
    const reply = llmData?.content || ''
    const startTs = Date.now()
    const extracted = extractIntent(reply);
    sandbox.history.push({ role: 'assistant', content: extracted.reply })
    sandbox.lastIntent = {
      valid: extracted.valid,
      intent: extracted.intent,
      capturedData: extracted.capturedData,
      rawJSON: extracted.rawJSON,
      durationMs: Date.now() - startTs
    }
  } catch (e) {
    if (!weaveOk) {
      const msg = (e && e.message) ? e.message : '织布失败';
      ElMessage.error('织布失败：' + msg)
      sandbox.history.push({
        role: 'assistant',
        content: `[织布失败] ${msg}\n\n提示：\n1. 请先「保存」资产包（织布需按 asset_id 读取已保存的 messages）\n2. 确认 asset_id 正确且未被删除`
      })
    } else {
      sandbox.history.push({
        role: 'assistant',
        content: `[LLM 调用失败] ${e?.message || e}\n\n提示：\n1. 请确认所选模型在「模型与推理配置」中已启用\n2. 检查平台或商户模型渠道配置与网络连通性\n3. 可前往模型与推理配置查看模型状态`
      })
      ElMessage.error('LLM 调用失败')
    }
  } finally {
    sandbox.running = false
    await nextTick()
    if (chatHistoryRef.value) {
      chatHistoryRef.value.scrollTop = chatHistoryRef.value.scrollHeight
    }
  }
};

onMounted(() => {
  loadSandboxModels()
  SystemApi.getInfo({ _silent: true })
    .then((info) => { platformEnabled.value = info?.platform_enabled === true })
    .catch(() => { platformEnabled.value = false })
  if (aid.value) {
    bundle.asset_id = aid.value
    loadBundle()
  }
})
</script>

<style scoped>
.playground {
  padding: 12px;
}
.header-card {
  margin-bottom: 12px;
}
.header-actions {
  display: flex;
  gap: 8px;
  padding-top: 4px;
}
.main-row {
  height: calc(100vh - 200px);
}
.left-panel, .right-panel {
  height: 100%;
  overflow: auto;
}
.panel-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-weight: 600;
}
.messages-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.message-card {
  border-left: 4px solid #409eff;
  padding: 8px 12px;
  background: #fafafa;
  border-radius: 4px;
}
.role-system {
  border-left-color: #f56c6c;
}
.role-user {
  border-left-color: #409eff;
}
.role-assistant {
  border-left-color: #67c23a;
}
.message-header {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 6px;
}
.hint {
  font-size: 12px;
  color: #909399;
}
.message-actions {
  margin-left: auto;
}
.message-textarea :deep(.el-textarea__inner) {
  font-family: 'Courier New', monospace;
  font-size: 13px;
}
.add-pair-row {
  margin-top: 12px;
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}
.config-section, .chat-section, .intent-section, .woven-section, .publish-section {
  margin-bottom: 16px;
  padding: 12px;
  background: #fafafa;
  border-radius: 4px;
}
.section-title {
  font-weight: 600;
  margin-bottom: 10px;
  padding-bottom: 6px;
  border-bottom: 1px dashed #dcdfe6;
}
.section-subtitle {
  font-size: 12px;
  color: #606266;
  margin-top: 8px;
  margin-bottom: 4px;
}
.chat-history {
  max-height: 240px;
  overflow-y: auto;
  background: #fff;
  padding: 8px;
  border-radius: 4px;
  border: 1px solid #ebeef5;
  margin-bottom: 8px;
}
.chat-msg {
  margin-bottom: 8px;
  padding: 6px 8px;
  border-radius: 4px;
}
.chat-user {
  background: #ecf5ff;
  border-left: 3px solid #409eff;
}
.chat-assistant {
  background: #f0f9eb;
  border-left: 3px solid #67c23a;
}
.chat-system {
  background: #fef0f0;
  border-left: 3px solid #f56c6c;
}
.chat-role {
  font-size: 11px;
  color: #909399;
  margin-bottom: 2px;
}
.chat-content {
  font-size: 13px;
  white-space: pre-wrap;
  word-break: break-word;
  margin: 0;
  font-family: inherit;
}
.chat-input-row {
  display: flex;
  gap: 8px;
  align-items: flex-end;
}
.intent-status {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-bottom: 6px;
}
.intent-label {
  font-size: 13px;
}
.intent-label code {
  background: #f5f7fa;
  padding: 2px 6px;
  border-radius: 3px;
  font-family: monospace;
}
.intent-json {
  background: #2d2d2d;
  color: #f8f8f2;
  padding: 8px;
  border-radius: 4px;
  font-size: 12px;
  font-family: 'Courier New', monospace;
  max-height: 160px;
  overflow: auto;
  margin: 0;
}
.captured-data pre {
  background: #f5f7fa;
  padding: 6px;
  border-radius: 4px;
  font-size: 12px;
  margin: 4px 0 0;
}
.woven-preview {
  background: #f5f7fa;
  padding: 8px;
  border-radius: 4px;
  font-size: 11px;
  max-height: 200px;
  overflow: auto;
  margin: 0;
}
.publish-btn {
  width: 100%;
}
.publish-hint {
  font-size: 11px;
  color: #909399;
  margin-left: 4px;
}
.model-config-hint {
  color: #909399;
  font-size: 12px;
  line-height: 1.5;
  margin-top: 4px;
}
.platform-status-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-top: 8px;
}
</style>
