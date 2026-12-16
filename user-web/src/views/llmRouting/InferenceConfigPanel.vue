<template>
  <div class="inference-config-panel">
    <el-card v-loading="loading">
      <template #header>
        <div class="panel-header">
          <div>
            <h3>{{ title }}</h3>
            <p class="panel-subtitle">
              {{ subtitle }}
            </p>
          </div>
          <div class="panel-actions">
            <el-tag
              v-if="form.enabled"
              :type="form.source === 'platform' ? 'warning' : 'success'"
              size="small"
            >
              {{ form.source === 'platform' ? '平台下发配置' : '商户自有配置' }}
            </el-tag>
            <el-tag
              v-else
              type="info"
              size="small"
            >
              未启用
            </el-tag>
            <el-button
              size="small"
              :loading="loading"
              @click="load"
            >
              <el-icon><Refresh /></el-icon>
              刷新
            </el-button>
          </div>
        </div>
      </template>

      <el-alert
        type="info"
        :closable="false"
        show-icon
        class="panel-hint"
        title="此处为商户统一推理配置，RAG 产品等其他页面通过下拉直接引用；保存后立即生效。"
      />

      <el-form
        :model="form"
        label-width="150px"
        class="config-form"
      >
        <el-form-item label="启用">
          <el-switch v-model="form.enabled" />
        </el-form-item>

        <el-form-item label="配置来源">
          <el-radio-group v-model="form.source">
            <el-radio value="direct">
              商户自有配置
            </el-radio>
            <el-radio value="platform">
              平台下发配置
            </el-radio>
          </el-radio-group>
        </el-form-item>

        <template v-if="form.source === 'platform'">
          <el-form-item label="平台供应商">
            <el-select
              v-model="selectedPlatformProvider"
              placeholder="请选择平台下发的供应商"
              style="width: 100%;"
            >
              <el-option
                v-for="option in platformOptions"
                :key="option.value"
                :label="option.label"
                :value="option.value"
              />
            </el-select>
          </el-form-item>
          <el-form-item label="模型">
            <el-input
              v-model="form.model"
              placeholder="平台下发模型"
            />
          </el-form-item>
          <el-form-item label="协议">
            <el-select
              v-model="form.protocol"
              clearable
              placeholder="默认协议"
              style="width: 100%;"
            >
              <el-option
                v-for="option in protocolOptions"
                :key="option.value"
                :label="option.label"
                :value="option.value"
              />
            </el-select>
          </el-form-item>
        </template>

        <template v-else>
          <el-form-item label="API BaseURL">
            <el-input
              v-model="form.base_url"
              placeholder="如 https://api.openai.com/v1"
            />
          </el-form-item>
          <el-form-item label="API Key">
            <el-input
              v-model="form.api_key"
              type="password"
              show-password
              :placeholder="form.api_key_set ? '已配置，留空保持不变' : '请输入 API Key'"
            />
          </el-form-item>
          <el-form-item label="模型">
            <el-input
              v-model="form.model"
              :placeholder="kind === 'embedding' ? '如 text-embedding-3-small' : '如 rerank-model'"
            />
          </el-form-item>
          <el-form-item label="协议">
            <el-select
              v-model="form.protocol"
              clearable
              placeholder="默认协议"
              style="width: 100%;"
            >
              <el-option
                v-for="option in protocolOptions"
                :key="option.value"
                :label="option.label"
                :value="option.value"
              />
            </el-select>
          </el-form-item>
          <el-form-item
            v-if="kind === 'embedding'"
            label="向量维度"
          >
            <el-select
              v-model="form.dimensions"
              style="width: 100%;"
            >
              <el-option
                label="1024（pgvector 兼容）"
                :value="1024"
              />
              <el-option
                label="0（不指定）"
                :value="0"
              />
            </el-select>
          </el-form-item>
        </template>

        <el-form-item>
          <el-button
            type="primary"
            :loading="saving"
            @click="save"
          >
            保存配置
          </el-button>
        </el-form-item>
      </el-form>
    </el-card>
  </div>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import { LlmRoutingApi } from '@/api/llmRouting.js'

const props = defineProps({
  kind: {
    type: String,
    required: true,
    validator: (value) => ['embedding', 'rerank'].includes(value)
  }
})

const loading = ref(false)
const saving = ref(false)
const platformProviders = ref([])

const form = reactive({
  enabled: false,
  source: 'direct',
  base_url: '',
  api_key: '',
  api_key_set: false,
  model: '',
  protocol: '',
  dimensions: 1024,
  provider_name: ''
})

const isEmbedding = computed(() => props.kind === 'embedding')
const title = computed(() => (isEmbedding.value ? 'Embedding 配置' : 'Rerank 配置'))
const subtitle = computed(() => (isEmbedding.value
  ? '管理商户统一使用的文本向量模型配置，供 RAG 产品与知识库检索引用'
  : '管理商户统一使用的重排模型配置，供 RAG 产品与知识库检索引用'))
const protocolOptions = computed(() => (isEmbedding.value
  ? [
      { label: 'OpenAI 兼容（openai）', value: 'openai' },
      { label: 'TEI 原生（tei）', value: 'tei' }
    ]
  : [
      { label: 'OpenAI 兼容（openai）', value: 'openai' },
      { label: 'TEI 原生（tei）', value: 'tei' },
      { label: 'DashScope 原生（dashscope）', value: 'dashscope' }
    ]))

const currentPlatformValue = computed(() => {
  if (!form.provider_name && !form.model) return ''
  return `${form.provider_name}||${form.model}`
})

const platformOptions = computed(() => {
  const options = platformProviders.value
    .filter(item => item.provider_name && item.model)
    .map(item => ({
      value: `${item.provider_name}||${item.model}`,
      label: `${item.display_name || item.provider_name}（${item.model}）`
    }))
  if (currentPlatformValue.value && !options.some(option => option.value === currentPlatformValue.value)) {
    options.unshift({
      value: currentPlatformValue.value,
      label: `${form.provider_name || '当前平台供应商'}（${form.model || '-'}）`
    })
  }
  return options
})

const selectedPlatformProvider = computed({
  get: () => currentPlatformValue.value,
  set: (value) => {
    if (!value) {
      form.provider_name = ''
      form.model = ''
      return
    }
    const selected = platformProviders.value.find(item => `${item.provider_name}||${item.model}` === value)
    if (selected) {
      form.provider_name = selected.provider_name
      form.model = selected.model
      form.protocol = selected.protocol || form.protocol
      return
    }
    const [providerName, model] = String(value).split('||')
    form.provider_name = providerName || ''
    form.model = model || ''
  }
})

const normalizeConfig = (response) => {
  if (!response) return null
  const data = response.data && typeof response.data === 'object' && !('enabled' in response)
    ? response.data
    : response
  if (!data || typeof data !== 'object') return null
  return data
}

const loadProviders = async () => {
  try {
    const res = isEmbedding.value
      ? await LlmRoutingApi.getEmbeddingPlatformProviders()
      : await LlmRoutingApi.getRerankPlatformProviders()
    platformProviders.value = Array.isArray(res) ? res : (res?.data || res?.list || [])
  } catch {
    platformProviders.value = []
  }
}

const load = async () => {
  loading.value = true
  try {
    const [configResponse] = await Promise.all([
      isEmbedding.value
        ? LlmRoutingApi.getTenantEmbeddingConfig()
        : LlmRoutingApi.getTenantRerankConfig(),
      loadProviders()
    ])
    const data = normalizeConfig(configResponse) || {}
    form.enabled = Boolean(data.enabled)
    form.source = data.source === 'platform' ? 'platform' : 'direct'
    form.base_url = data.base_url || ''
    form.api_key = ''
    form.api_key_set = Boolean(data.api_key_set)
    form.model = data.model || ''
    form.protocol = data.protocol || ''
    form.dimensions = data.dimensions || 1024
    form.provider_name = data.provider_name || ''
  } catch (error) {
    ElMessage.error(`加载配置失败: ${error?.message || '请稍后重试'}`)
  } finally {
    loading.value = false
  }
}

const save = async () => {
  saving.value = true
  try {
    const platformSource = form.source === 'platform'
    const payload = {
      enabled: form.enabled,
      source: platformSource ? 'platform' : '',
      provider_name: platformSource ? form.provider_name : '',
      base_url: platformSource ? '' : form.base_url,
      api_key: platformSource ? '' : form.api_key,
      model: form.model,
      protocol: form.protocol,
      accounts: []
    }
    if (isEmbedding.value) {
      payload.dimensions = Number(form.dimensions) || 0
    }
    const res = isEmbedding.value
      ? await LlmRoutingApi.updateTenantEmbeddingConfig(payload)
      : await LlmRoutingApi.updateTenantRerankConfig(payload)
    ElMessage.success(res?.message || '保存成功')
    await load()
  } catch (error) {
    ElMessage.error(`保存失败: ${error?.message || '请稍后重试'}`)
  } finally {
    saving.value = false
  }
}

onMounted(() => {
  load()
})

defineExpose({ load })
</script>

<style scoped lang="scss">
.inference-config-panel { padding: 4px 0; }
.panel-header {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 16px;
  h3 { margin: 0 0 6px 0; font-size: 16px; }
}
.panel-subtitle { margin: 0; color: #909399; font-size: 13px; }
.panel-actions { display: flex; align-items: center; gap: 8px; flex-shrink: 0; }
.panel-hint { margin-bottom: 18px; }
.config-form { max-width: 720px; }
</style>
