<template>
  <div class="geo-page">
    <div class="p-4">
      <el-row
        :gutter="16"
        class="mb-4"
      >
        <el-col :span="8">
          <el-card>
            <el-statistic
              title="可用平台"
              :value="availablePlatforms.length"
            />
          </el-card>
        </el-col>
        <el-col :span="8">
          <el-card>
            <el-statistic
              title="当前可选文章"
              :value="articles.length"
            />
          </el-card>
        </el-col>
        <el-col :span="8">
          <el-card>
            <el-statistic
              title="当前页发布记录"
              :value="records.length"
            />
          </el-card>
        </el-col>
      </el-row>

    
      <el-card class="mb-4">
        <template #header>
          <div class="flex items-center justify-between">
            <span class="font-bold">可用平台列表</span>
            <el-button
              size="small"
              type="primary"
              @click="loadAll"
            >
              刷新
            </el-button>
          </div>
        </template>
        <el-table
          v-loading="platformsLoading"
          :data="availablePlatforms"
          size="small"
        >
          <el-table-column
            prop="display_name"
            label="平台"
            width="160"
          >
            <template #default="{ row }">
              <a
                v-if="row.url"
                :href="row.url"
                target="_blank"
                class="platform-link"
              >{{ row.display_name }}</a>
              <span v-else>{{ row.display_name }}</span>
            </template>
          </el-table-column>
          <el-table-column
            prop="name"
            label="标识"
            width="160"
          />
          <el-table-column
            label="能力类型"
            width="110"
          >
            <template #default="{ row }">
              <el-tag
                v-if="row.capability === 'real_api'"
                type="success"
                size="small"
              >
                真实 API
              </el-tag>
              <el-tag
                v-else-if="row.capability === 'cookie_gray'"
                type="warning"
                size="small"
              >
                Cookie
              </el-tag>
              <el-tag
                v-else-if="row.capability === 'manual'"
                type="info"
                size="small"
              >
                手动复制
              </el-tag>
              <el-tag
                v-else
                type="info"
                size="small"
              >
                {{ row.capability || '未知' }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column
            label="认证方式"
            width="110"
          >
            <template #default="{ row }">
              <span class="auth-type">{{ authLabel(row.auth_type) }}</span>
            </template>
          </el-table-column>
          <el-table-column
            label="状态"
            width="130"
          >
            <template #default="{ row }">
              <el-tag
                v-if="row.capability === 'manual'"
                type="info"
                size="small"
              >
                无需配置
              </el-tag>
              <el-tag
                v-else-if="isConfigured(row.name)"
                type="success"
                size="small"
              >
                已配置
              </el-tag>
              <el-tag
                v-else
                type="info"
                size="small"
              >
                未配置账号
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column
            label="说明"
            min-width="360"
          >
            <template #default="{ row }">
              <span
                v-if="row.name && row.name.includes('github')"
                class="hint"
              >
                访问 <a
                  href="https://github.com/settings/tokens"
                  target="_blank"
                >https://github.com/settings/tokens</a> 创建 Personal Access Token（classic，勾选 repo 权限）；账号里 AppKey 填 owner，Secret 填 Token（也兼容 <code>GITHUB_TOKEN</code> 环境变量）
              </span>
              <span
                v-else-if="row.name === 'medium'"
                class="hint"
              >
                Medium 没有开放写接口，仅支持“发布后复制正文到编辑器”的手动流程；不要把它当成可自动发布的平台。
              </span>
              <span
                v-else-if="row.name === 'wordpress'"
                class="hint"
              >
                配置账号：AppKey 填 WordPress 用户名，Secret 填“用户 → 应用密码”生成的专用密码，额外配置填
                <code>{"endpoint":"https://你的站点/xmlrpc.php"}</code>。
              </span>
              <span
                v-else-if="row.name === 'webhook'"
                class="hint"
              >
                配置账号：AppKey 留空，Secret 填可选 HMAC 密钥，额外配置填
                <code>{"url":"https://你的接收端"}</code>；发布会 POST 文章 JSON（带 X-GEO-Signature）。
              </span>
              <span
                v-else-if="row.capability === 'manual'"
                class="hint"
              >该平台仅支持手动复制发布。</span>
              <span
                v-else-if="row.capability === 'real_api'"
                class="hint"
              >需配置账号凭据后可发布</span>
              <span
                v-else
                class="hint"
              >—</span>
            </template>
          </el-table-column>
          <el-table-column
            label="操作"
            width="200"
          >
            <template #default="{ row }">
              <el-button
                size="small"
                :disabled="row.capability === 'manual'"
                @click="openAccountDialog(row)"
              >
                {{ row.capability === 'manual' ? '无需配置' : '配置账号' }}
              </el-button>
            </template>
          </el-table-column>
        </el-table>
        <div
          v-if="filteredCount === 0"
          class="empty-hint"
        >
          暂无可用平台。需要在后端配置 API Token 后可发布。
        </div>
      </el-card>

    
      <el-card class="mb-4">
        <template #header>
          <span class="font-bold">发布 Pipeline</span>
        </template>
        <div class="flex items-center gap-4 mb-4 flex-wrap">
          <el-select
            v-model="selectedArticle"
            :disabled="pipelineRunning"
            placeholder="选择文章"
            size="small"
            style="width:260px"
          >
            <el-option
              v-for="a in articles"
              :key="a.id"
              :label="a.title || a.id"
              :value="a.id"
            />
          </el-select>
          <el-select
            v-model="selectedPlatforms"
            :disabled="pipelineRunning"
            multiple
            placeholder="选择发布平台"
            size="small"
            style="min-width:260px"
          >
            <el-option
              v-for="p in realApiPlatforms"
              :key="p.name"
              :label="p.display_name + ' (真实API)'"
              :value="p.name"
            />
          </el-select>
          <el-button
            size="small"
            type="primary"
            :disabled="!selectedArticle || !selectedPlatforms.length"
            :loading="pipelineRunning"
            @click="runPipeline"
          >
            执行发布
          </el-button>
        </div>
        <p v-if="pipelineStatuses.length">
          本次发布文章：{{ articleTitle(publishedArticle) }}
        </p>
        <el-table
          v-if="pipelineStatuses.length"
          :data="pipelineStatuses"
          size="small"
        >
          <el-table-column
            prop="platform"
            label="平台"
            width="160"
          />
          <el-table-column
            prop="status"
            label="状态"
            width="120"
          >
            <template #default="{ row }">
              <el-tag
                :type="statusType(row.status)"
                size="small"
              >
                {{ statusLabel(row.status) }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column
            prop="message"
            label="消息"
            min-width="200"
            show-overflow-tooltip
          />
          <el-table-column
            prop="url"
            label="发布链接"
            min-width="200"
          >
            <template #default="{ row }">
              <a
                v-if="row.url"
                :href="row.url"
                target="_blank"
              >{{ row.url }}</a>
              <span v-else>-</span>
            </template>
          </el-table-column>
        </el-table>
      </el-card>

    
      <el-card>
        <template #header>
          <span class="font-bold">发布记录</span>
        </template>
        <el-table
          v-loading="recordsLoading"
          :data="records"
          size="small"
        >
          <el-table-column
            label="文章"
            min-width="160"
            show-overflow-tooltip
          >
            <template #default="{ row }">
              {{ articleTitle(row.article_id) }}
            </template>
          </el-table-column>
          <el-table-column
            prop="platform"
            label="平台"
            width="160"
          />
          <el-table-column
            prop="status"
            label="状态"
            width="100"
          >
            <template #default="{ row }">
              <el-tag
                :type="statusType(row.status)"
                size="small"
              >
                {{ statusLabel(row.status) }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column
            prop="error"
            label="错误信息"
            min-width="200"
            show-overflow-tooltip
          >
            <template #default="{ row }">
              {{ row.error || '-' }}
            </template>
          </el-table-column>
          <el-table-column
            prop="published_url"
            label="发布链接"
            min-width="220"
            show-overflow-tooltip
          >
            <template #default="{ row }">
              <a
                v-if="row.published_url"
                :href="row.published_url"
                target="_blank"
              >{{ row.published_url }}</a>
              <span v-else>-</span>
            </template>
          </el-table-column>
          <el-table-column
            prop="created_at"
            label="时间"
            width="180"
          >
            <template #default="{ row }">
              {{ fmtTime(row.created_at) }}
            </template>
          </el-table-column>
        </el-table>
        <div
          v-if="records.length === 0"
          class="empty-hint"
        >
          暂无发布记录
        </div>
      </el-card>

    
      <el-dialog
        v-model="accountDialogVisible"
        :title="`配置 ${currentPlatform?.display_name} Token`"
        width="480px"
      >
        <el-form
          :model="accountForm"
          label-width="120px"
        >
          <el-form-item label="AppKey / UserID">
            <el-input
              v-model="accountForm.app_key"
              placeholder="填入平台 AppKey 或 UserID"
            />
          </el-form-item>
          <el-form-item label="Secret / Token">
            <el-input
              v-model="accountForm.secret"
              type="text"
              placeholder="填入 Secret 或 OAuth Token"
            />
          </el-form-item>
          <el-form-item label="额外配置">
            <el-input
              v-model="accountForm.extra"
              type="textarea"
              :rows="3"
              placeholder="JSON 格式，可选"
            />
          </el-form-item>
        </el-form>
        <template #footer>
          <el-button @click="accountDialogVisible = false">
            取消
          </el-button>
          <el-button
            type="primary"
            @click="saveAccount"
          >
            保存
          </el-button>
        </template>
      </el-dialog>
    </div>
  </div>
</template>

<script setup>
import { ref, computed, reactive, onMounted, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { geoApi } from '@/api/geo.js'
import { isUserReportedError } from '@/utils/errorReporting'
import {
  listPlatforms as fetchPlatforms,
  listPlatformAccounts,
  savePlatformAccount,
  publishToPlatform,
  listPlatformPublishRecords
} from '@/api/geoPlatform.js'
import { fmtTime } from '@/utils/time'

const allPlatforms = ref([]);
const platformsLoading = ref(false)
const accounts = ref({})
const articles = ref([])
const records = ref([])
const recordsLoading = ref(false)

const selectedArticle = ref(null)
const selectedPlatforms = ref([])
const pipelineRunning = ref(false)
const pipelineStatuses = ref([])
const publishedArticle = ref(null)

const accountDialogVisible = ref(false)
const currentPlatform = ref(null)
const accountForm = reactive({ app_key: '', secret: '', extra: '' })

const availablePlatforms = computed(() => {
  return allPlatforms.value.filter(p => {
    const cap = p.capability
    if (cap === 'stub') return false
    if (cap === 'cookie_gray' && !p.has_account) return false
    return true
  })
});

const filteredCount = computed(() => availablePlatforms.value.length)

const realApiPlatforms = computed(() =>
  availablePlatforms.value.filter(p => p.capability === 'real_api')
)

const configuredPlatformNames = computed(() =>
  Object.keys(accounts.value).filter(k => accounts.value[k]?.has_credentials)
)

const isConfigured = (name) => configuredPlatformNames.value.includes(name)

const authLabel = (t) => {
  const map = { token: 'API Token', oauth: 'OAuth', cookie: 'Cookie', xmlrpc: 'XML-RPC', webhook: 'Webhook', manual: '手动', custom: '自定义' }
  return map[t] || t || '-'
}

const articleTitle = (id) => {
  if (!id) return '-'
  const found = articles.value.find(a => a.id === id)
  return found?.title || id
}

const statusLabel = (s) => ({
  pending: '待发布', running: '发布中', success: '成功', done: '完成',
  failed: '失败', error: '失败', copied: '已发布', unknown: '结果未确认'
}[s] || s || '-')

const statusType = (s) => {
  if (s === 'success' || s === 'done' || s === 'copied') return 'success'
  if (s === 'failed' || s === 'error') return 'danger'
  if (s === 'running' || s === 'pending') return 'warning'
  return 'info'
}

const loadAll = async () => {
  await Promise.all([loadPlatforms(), loadAccounts(), loadArticles(), loadRecords()])
}

const loadPlatforms = async () => {
  platformsLoading.value = true
  try {
    const data = await fetchPlatforms()
    allPlatforms.value = Array.isArray(data) ? data : []
  } catch {
    allPlatforms.value = []
  } finally {
    platformsLoading.value = false
  }
}

const loadAccounts = async () => {
  try {
    const data = await listPlatformAccounts()
    const items = Array.isArray(data) ? data : (data?.list || data?.items || [])
    accounts.value = items.reduce((acc, a) => {
      acc[a.platform || a.name || a.key] = a
      return acc
    }, {})
  } catch { /* 忽略：清理/存储/恢复类 best-effort 操作 */ }
}

const loadArticles = async () => {
  try {
    const data = await geoApi.getArticleList({ page: 1, limit: 20 })
    articles.value = data?.list || data?.items || (Array.isArray(data) ? data : [])
  } catch { articles.value = [] }
}

let recordsRequest = 0
const loadRecords = async () => {
  const request = ++recordsRequest
  records.value = []
  recordsLoading.value = true
  try {
    const data = await listPlatformPublishRecords(selectedArticle.value)
    if (request !== recordsRequest) return
    records.value = Array.isArray(data) ? data : (data?.list || data?.items || [])
  } catch {
    if (request === recordsRequest) records.value = []
  } finally {
    if (request === recordsRequest) recordsLoading.value = false
  }
}

const openAccountDialog = (p) => {
  currentPlatform.value = p
  const existing = accounts.value[p.name] || accounts.value[p.key] || {}
  accountForm.app_key = existing.app_key || existing.appKey || ''
  accountForm.secret = existing.secret || existing.token || ''
  accountForm.extra = typeof existing.extra === 'string' ? existing.extra : JSON.stringify(existing.extra || {})
  accountDialogVisible.value = true
}

const parseExtraCredentials = () => {
  const raw = String(accountForm.extra || '').trim()
  if (!raw || raw === '{}') return {}
  try {
    const obj = JSON.parse(raw)
    return obj && typeof obj === 'object' && !Array.isArray(obj) ? obj : {}
  } catch {
    return null
  }
}

const validateAccountForm = () => {
  const platform = currentPlatform.value.name || currentPlatform.value.key
  const appKey = String(accountForm.app_key || '').trim()
  const secret = String(accountForm.secret || '').trim()
  const extra = parseExtraCredentials()
  if (extra === null) {
    ElMessage.warning('额外配置必须是 JSON 对象，例如 {"endpoint":"https://..."}')
    return false
  }
  const extraValue = (...keys) => {
    for (const key of keys) {
      const value = extra[key]
      if (typeof value === 'string' && value.trim()) return value.trim()
    }
    return ''
  }
  if (platform.startsWith('github') && !secret) {
    ElMessage.warning('GitHub 平台需要在 Secret/Token 填写 access_token')
    return false
  }
  if (platform === 'wordpress') {
    if (!extraValue('endpoint', 'url')) {
      ElMessage.warning('WordPress 需要在额外配置填写 {"endpoint":"https://站点/xmlrpc.php"}')
      return false
    }
    if (!appKey) {
      ElMessage.warning('WordPress 需要在 AppKey/UserID 填写用户名')
      return false
    }
    if (!secret) {
      ElMessage.warning('WordPress 需要在 Secret/Token 填写应用密码')
      return false
    }
  }
  if (platform === 'webhook' && !extraValue('url', 'endpoint')) {
    ElMessage.warning('webhook 需要在额外配置填写 {"url":"https://..."}')
    return false
  }
  return true
}

const saveAccount = async () => {
  if (!validateAccountForm()) return
  try {
    await savePlatformAccount({
      platform: currentPlatform.value.name || currentPlatform.value.key,
      app_key: accountForm.app_key,
      secret: accountForm.secret,
      extra: accountForm.extra
    })
    ElMessage.success('保存成功')
    accountDialogVisible.value = false
    await loadAccounts()
  } catch (e) {
    if (!isUserReportedError(e)) ElMessage.error(e?.message || '保存失败')
  }
}

const runPipeline = async () => {
  if (pipelineRunning.value) return
  const articleId = selectedArticle.value
  const targets = [...new Set(selectedPlatforms.value)]
  if (!articleId || !articles.value.some(article => article.id === articleId) || !targets.length ||
      targets.some(name => !realApiPlatforms.value.some(platform => platform.name === name))) {
    ElMessage.warning('请选择文章和发布平台')
    return
  }
  pipelineRunning.value = true
  publishedArticle.value = articleId
  pipelineStatuses.value = targets.map(platform => ({ platform, status: 'pending' }))
  try {
    for (const row of pipelineStatuses.value) {
      row.status = 'running'
      try {
        const result = await publishToPlatform(articleId, row.platform)
        row.status = result?.id && result.status ? result.status : 'unknown'
        row.message = result?.message || result?.error || statusLabel(row.status)
        row.url = result?.published_url || ''
      } catch (err) {
        row.status = 'failed'
        row.message = err?.message || '发布失败'
      }
    }
    const successes = pipelineStatuses.value.filter(row => statusType(row.status) === 'success').length
    const failures = pipelineStatuses.value.filter(row => statusType(row.status) === 'danger').length
    if (successes === targets.length) ElMessage.success(`${successes} 个平台发布成功`)
    else if (failures === targets.length) ElMessage.error('全部平台发布失败，请查看本次结果')
    else ElMessage.warning(`发布成功 ${successes}，失败 ${failures}，待确认 ${targets.length - successes - failures}`)
  } finally {
    loadRecords()
    pipelineRunning.value = false
  }
}

watch(selectedArticle, loadRecords)
onMounted(loadAll)
</script>

<style lang="scss" scoped>
.platform-link {
  color: var(--el-color-primary);
  text-decoration: none;
  &:hover { text-decoration: underline; }
}
.auth-type {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.hint {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.empty-hint {
  text-align: center;
  padding: 24px;
  color: var(--el-text-color-secondary);
  font-size: 13px;
}
.hidden-hint {
  margin-top: 12px;
}
</style>
