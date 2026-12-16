<template>
  <div class="rag-product-management">
    <el-card>
      <template #header>
        <div class="card-header">
          <span>RAG产品管理</span>
          <el-button 
            type="primary" 
            @click="showCreateDialog"
          >
            {{ $t('新增产品') }}
          </el-button>
        </div>
      </template>
      
      <el-table 
        v-loading="loading" 
        :data="products"
        style="width: 100%"
      >
        <el-table-column
          prop="name"
          label="产品名称"
          width="150"
        />
        <el-table-column
          prop="category"
          label="类别"
          width="100"
        >
          <template #default="{ row }">
            <el-tag :type="getCategoryTagType(row.category)">
              {{ getCategoryLabel(row.category) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          prop="llm_model"
          label="LLM模型"
          width="150"
        />
        <el-table-column
          prop="temperature"
          label="温度值"
          width="100"
        >
          <template #default="{ row }">
            {{ row.temperature.toFixed(2) }}
          </template>
        </el-table-column>
        <el-table-column
          prop="max_tokens"
          label="最大Token"
          width="100"
        >
          <template #default="{ row }">
            {{ row.max_tokens }}
          </template>
        </el-table-column>
        <el-table-column
          prop="top_p"
          label="Top-P"
          width="100"
        >
          <template #default="{ row }">
            {{ row.top_p.toFixed(2) }}
          </template>
        </el-table-column>
        <el-table-column
          prop="description"
          label="描述"
          show-overflow-tooltip
        />
        <el-table-column
          label="状态"
          width="100"
        >
          <template #default="{ row }">
            <el-tag :type="row.is_active ? 'success' : 'info'">
              {{ row.is_active ? '激活' : '未激活' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="创建时间"
          width="180"
        >
          <template #default="{ row }">
            {{ fmtTime(row.created_at) }}
          </template>
        </el-table-column>
        <el-table-column
          label="操作"
          width="200"
        >
          <template #default="{ row }">
            <el-button
              size="small"
              @click="editProduct(row)"
            >
              编辑
            </el-button>
            <el-button 
              size="small" 
              :type="row.is_active ? 'warning' : 'success'"
              @click="toggleActive(row)"
            >
              {{ row.is_active ? '停用' : '激活' }}
            </el-button>
            <el-button
              size="small"
              type="danger"
              @click="deleteProduct(row.id)"
            >
              删除
            </el-button>
          </template>
        </el-table-column>
      </el-table>
      
      <el-pagination
        v-model:current-page="pagination.page"
        v-model:page-size="pagination.pageSize"
        :page-sizes="[10, 20, 50, 100]"
        :total="pagination.total"
        layout="total, sizes, prev, pager, next, jumper"
        style="margin-top: 20px; text-align: right;"
        @size-change="handleSizeChange"
        @current-change="handleCurrentChange"
      />
    </el-card>
    
    
    <el-dialog 
      v-model="dialogVisible" 
      :title="dialogTitle" 
      class="rag-product-dialog"
      width="min(720px, calc(100vw - 32px))"
      top="5vh"
      @close="resetForm"
    >
      <el-form 
        ref="formRef" 
        :model="form" 
        :rules="rules"
        class="rag-product-form"
        label-width="120px"
      >
        <el-form-item
          label="产品名称"
          prop="name"
        >
          <el-input 
            v-model="form.name" 
            placeholder="请输入产品名称"
            :disabled="!!form.id"
          />
        </el-form-item>
        
        <el-form-item
          label="产品类别"
          prop="category"
        >
          <el-input 
            v-model="form.category" 
            placeholder="请输入产品类别"
            style="width: 100%;"
          />
        </el-form-item>
        
        <el-form-item label="LLM模型">
          <el-select
            v-model="form.llm_provider_config.provider_ref"
            filterable
            clearable
            placeholder="请选择 LLM 模型配置"
            style="width: 100%;"
            @change="handleLlmProviderChange"
          >
            <el-option
              v-for="item in llmModelOptions"
              :key="item.name"
              :label="item.label"
              :value="item.name"
              :disabled="item.disabled"
            />
          </el-select>
          <div class="field-hint">
            引用「模型与推理配置」中的 LLM 模型；留空表示沿用历史产品配置。
          </div>
        </el-form-item>
        
        <el-form-item
          label="温度值"
          prop="temperature"
        >
          <el-slider
            v-model="form.temperature"
            :min="0"
            :max="2"
            :step="0.01"
            show-input
          />
        </el-form-item>

        <el-form-item
          label="Top-P值"
          prop="top_p"
        >
          <el-slider
            v-model="form.top_p"
            :min="0"
            :max="1"
            :step="0.01"
            show-input
          />
        </el-form-item>

        <el-form-item
          label="最大Token数"
          prop="max_tokens"
        >
          <el-input-number
            v-model="form.max_tokens"
            :min="1"
            :max="4096"
            style="width: 100%;"
          />
        </el-form-item>

        <el-form-item
          label="频率惩罚"
          prop="frequency_penalty"
        >
          <el-slider
            v-model="form.frequency_penalty"
            :min="-2"
            :max="2"
            :step="0.01"
            show-input
          />
        </el-form-item>
        
        <el-form-item
          label="存在惩罚"
          prop="presence_penalty"
        >
          <el-slider
            v-model="form.presence_penalty"
            :min="-2"
            :max="2"
            :step="0.01"
            show-input
          />
        </el-form-item>
        
        <el-divider content-position="left">
          推理配置引用（在模型与推理配置中统一管理）
        </el-divider>

        <el-alert
          type="info"
          :closable="false"
          show-icon
          class="inference-config-link"
        >
          <template #title>
            <span>LLM、Embedding、Rerank 的地址、密钥与模型已集中到统一页面管理。</span>
            <el-button
              link
              type="primary"
              @click="goInferenceConfig"
            >
              前往模型与推理配置
            </el-button>
          </template>
        </el-alert>

        <el-divider content-position="left">
          文本向量 text-embedding
        </el-divider>
        <el-form-item label="Embedding配置">
          <el-select
            v-model="form.embedding_provider_config.provider_ref"
            style="width: 100%;"
          >
            <el-option
              :label="embeddingTenantOptionLabel"
              value="tenant"
            />
            <el-option
              v-if="hasLegacyEmbedding"
              label="历史自定义配置（建议迁移到统一配置）"
              value=""
            />
          </el-select>
        </el-form-item>
        <el-form-item label="维度">
          <el-input-number
            v-model="form.embedding_provider_config.dimension"
            :min="256"
            :max="4096"
            :step="128"
          />
        </el-form-item>
        <el-form-item label="启用">
          <el-switch v-model="form.embedding_provider_config.enabled" />
        </el-form-item>

        
        <el-divider content-position="left">
          重排 rerank
        </el-divider>
        <el-form-item label="Rerank配置">
          <el-select
            v-model="form.rerank_provider_config.provider_ref"
            style="width: 100%;"
          >
            <el-option
              :label="rerankTenantOptionLabel"
              value="tenant"
            />
            <el-option
              v-if="hasLegacyRerank"
              label="历史自定义配置（建议迁移到统一配置）"
              value=""
            />
          </el-select>
        </el-form-item>
        <el-form-item label="启用">
          <el-switch v-model="form.rerank_provider_config.enabled" />
        </el-form-item>

        <el-form-item label="产品描述">
          <el-input 
            v-model="form.description" 
            type="textarea"
            :rows="3"
            placeholder="请输入产品描述"
          />
        </el-form-item>
        
        <el-form-item label="激活状态">
          <el-switch
            v-model="form.is_active"
            active-text="激活"
            inactive-text="未激活"
          />
        </el-form-item>
      </el-form>
      
      <template #footer>
        <span class="dialog-footer">
          <el-button @click="dialogVisible = false">取消</el-button>
          <el-button
            type="primary"
            @click="submitForm"
          >确定</el-button>
        </span>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import i18n from '@/i18n'

import { ref, reactive, computed, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { ragProductConfigAPI } from '@/api/ragProductConfig'
import { LlmRoutingApi } from '@/api/llmRouting.js'
import { fmtTime } from '@/utils/time'

const router = useRouter()
const products = ref([])
const loading = ref(false)
const dialogVisible = ref(false)
const formRef = ref()
const llmProviders = ref([])
const embeddingCentralConfig = ref(null)
const rerankCentralConfig = ref(null)

const createLlmProviderConfig = () => ({ model: '', provider_ref: '' })
const createEmbeddingProviderConfig = () => ({ dimension: 1024, enabled: true, provider_ref: 'tenant' })
const createRerankProviderConfig = () => ({ enabled: true, provider_ref: 'tenant' })

const createDefaultForm = () => ({
  id: '',
  name: '',
  category: '',
  temperature: 0.7,
  max_tokens: 1000,
  top_p: 0.9,
  frequency_penalty: 0.5,
  presence_penalty: 0.5,
  description: '',
  is_active: true,
  llm_provider_config: createLlmProviderConfig(),
  embedding_provider_config: createEmbeddingProviderConfig(),
  rerank_provider_config: createRerankProviderConfig()
})

const form = reactive(createDefaultForm())

const rules = {
  name: [
    { required: true, message: i18n.global.t('请输入产品名称'), trigger: 'blur' },
    { min: 1, max: 50, message: i18n.global.t('长度在 1 到 50 个字符'), trigger: 'blur' }
  ],
  category: [
    { required: true, message: i18n.global.t('请选择产品类别'), trigger: 'change' }
  ],
  temperature: [
    { required: true, message: i18n.global.t('请输入温度值'), trigger: 'blur' },
    { type: 'number', min: 0, max: 2, message: i18n.global.t('温度值必须在 0 到 2 之间'), trigger: 'blur' }
  ],
  max_tokens: [
    { required: true, message: i18n.global.t('请输入最大Token数'), trigger: 'blur' },
    { type: 'number', min: 1, max: 4096, message: i18n.global.t('最大Token数必须在 1 到 4096 之间'), trigger: 'blur' }
  ],
  top_p: [
    { required: true, message: i18n.global.t('请输入Top-P值'), trigger: 'blur' },
    { type: 'number', min: 0, max: 1, message: i18n.global.t('Top-P值必须在 0 到 1 之间'), trigger: 'blur' }
  ],
  frequency_penalty: [
    { required: true, message: i18n.global.t('请输入频率惩罚值'), trigger: 'blur' },
    { type: 'number', min: -2, max: 2, message: i18n.global.t('频率惩罚值必须在 -2 到 2 之间'), trigger: 'blur' }
  ],
  presence_penalty: [
    { required: true, message: i18n.global.t('请输入存在惩罚值'), trigger: 'blur' },
    { type: 'number', min: -2, max: 2, message: i18n.global.t('存在惩罚值必须在 -2 到 2 之间'), trigger: 'blur' }
  ]
}

const pagination = reactive({
  page: 1,
  pageSize: 20,
  total: 0
})

const dialogTitle = computed(() => {
  return form.id ? '编辑RAG产品' : '新增RAG产品'
})

const llmModelOptions = computed(() => {
  const sourceLabel = (item) => {
    if (item.source === 'platform') return '平台下发'
    if (item.source === 'self') return '商户自有'
    return ''
  }
  const options = llmProviders.value.map(item => {
    const suffix = [
      sourceLabel(item),
      item.enabled === false ? '已禁用' : ''
    ].filter(Boolean).join(' · ')
    const baseLabel = item.display_name
      ? `${item.display_name}（${item.model || item.name}）`
      : `${item.name}${item.model ? `（${item.model}）` : ''}`
    return {
      name: item.name,
      disabled: item.enabled === false,
      label: suffix ? `${baseLabel}${`（${suffix}）`}` : baseLabel
    }
  })
  const currentRef = form.llm_provider_config.provider_ref
  if (currentRef && !options.some(item => item.name === currentRef)) {
    options.unshift({
      name: currentRef,
      disabled: false,
      label: `${currentRef}（当前引用${form.llm_provider_config.model ? `：${form.llm_provider_config.model}` : ''}）`
    })
  }
  return options
})

const hasLegacyEmbedding = computed(() => (
  form.embedding_provider_config.provider_ref !== 'tenant' && Boolean(form.embedding_provider_config.base_url)
))
const hasLegacyRerank = computed(() => (
  form.rerank_provider_config.provider_ref !== 'tenant' && Boolean(form.rerank_provider_config.base_url)
))

const describeCentralConfig = (config, fallbackLabel) => {
  if (!config || !config.enabled) return fallbackLabel
  const sourceLabel = config.source === 'platform' ? '平台下发' : '商户自有'
  if (config.source === 'platform' && config.provider_name) {
    return `${fallbackLabel}（当前：${sourceLabel} ${config.provider_name} / ${config.model || '-'}）`
  }
  return `${fallbackLabel}（当前：${sourceLabel} ${config.model || '-'}）`
}

const embeddingTenantOptionLabel = computed(() => describeCentralConfig(embeddingCentralConfig.value, '跟随统一配置'))
const rerankTenantOptionLabel = computed(() => describeCentralConfig(rerankCentralConfig.value, '跟随统一配置'))

const handleLlmProviderChange = (providerName) => {
  const selected = llmProviders.value.find(item => item.name === providerName)
  if (!selected) return
  form.llm_provider_config.model = selected.model || ''
}

const goInferenceConfig = () => {
  dialogVisible.value = false
  router?.push('/llmRouting/list')
}

const normalizeApiData = (response) => {
  if (!response) return null
  if (response.data && typeof response.data === 'object' && !('enabled' in response)) return response.data
  return response
}

const loadInferenceOptions = async () => {
  try {
    const res = await LlmRoutingApi.getModelList()
    const list = Array.isArray(res) ? res : (res?.list || res?.items || res?.data || [])
    llmProviders.value = list.filter(item => item && item.name && item.model)
  } catch {
    llmProviders.value = []
  }
  try {
    embeddingCentralConfig.value = normalizeApiData(await LlmRoutingApi.getTenantEmbeddingConfig())
  } catch {
    embeddingCentralConfig.value = null
  }
  try {
    rerankCentralConfig.value = normalizeApiData(await LlmRoutingApi.getTenantRerankConfig())
  } catch {
    rerankCentralConfig.value = null
  }
}

onMounted(() => {
  loadProducts()
  loadInferenceOptions()
})

const CATEGORY_LABELS = {
  agent_persona: '智能体人设',
  sales_script: '销售脚本',
  knowledge: '知识库',
  prompt: '提示词',
  workflow: '工作流',
  tool: '工具'
};
const getCategoryLabel = (c) => CATEGORY_LABELS[c] || c || '-'
const getCategoryTagType = (category) => {
  if (!category)
    return 'info';

  const types = ['primary', 'success', 'warning', 'danger', 'info']
  let hash = 0
  for (let i = 0; i < category.length; i++) {
    const char = category.charCodeAt(i)
    hash = ((hash << 5) - hash) + char
    hash = hash & hash;
  }
  const index = Math.abs(hash) % types.length
  return types[index]
}

const loadProducts = async () => {
  loading.value = true
  try {
    const response = await ragProductConfigAPI.getRagProducts({
      page: pagination.page,
      page_size: pagination.pageSize
    })
    products.value = response?.list || response?.items || [];
    pagination.total = response?.total ?? products.value.length
  } catch (error) {
    ElMessage.error('加载RAG产品失败: ' + error.message)
  } finally {
    loading.value = false
  }
}

const showCreateDialog = () => {
  resetForm()
  dialogVisible.value = true
}

const editProduct = (product) => {
  const defaults = createDefaultForm()
  const llmConfig = { ...defaults.llm_provider_config, ...(product.llm_provider_config || {}) }
  const embeddingConfig = { ...defaults.embedding_provider_config, ...(product.embedding_provider_config || {}) }
  const rerankConfig = { ...defaults.rerank_provider_config, ...(product.rerank_provider_config || {}) }
  if (!embeddingConfig.provider_ref) {
    embeddingConfig.provider_ref = embeddingConfig.base_url ? '' : 'tenant'
  }
  if (!rerankConfig.provider_ref) {
    rerankConfig.provider_ref = rerankConfig.base_url ? '' : 'tenant'
  }
  Object.assign(form, defaults, product, {
    temperature: product.temperature ?? 0.7,
    max_tokens: product.max_tokens ?? 1000,
    top_p: product.top_p ?? 0.9,
    frequency_penalty: product.frequency_penalty ?? 0.5,
    presence_penalty: product.presence_penalty ?? 0.5,
    llm_provider_config: llmConfig,
    embedding_provider_config: embeddingConfig,
    rerank_provider_config: rerankConfig
  })
  loadInferenceOptions()
  dialogVisible.value = true
}

const toggleActive = async (product) => {
  try {
    await ElMessageBox.confirm(
      `确认${product.is_active ? '停用' : '激活'}该RAG产品吗？`,
      '提示',
      {
        confirmButtonText: '确定',
        cancelButtonText: '取消',
        type: 'warning'
      }
    )
    
    const updatedProduct = {
      ...product,
      is_active: !product.is_active
    }
    
    await ragProductConfigAPI.updateRagProduct(product.id, updatedProduct)
    ElMessage.success(`${product.is_active ? '停用' : '激活'}成功`)
    loadProducts()
  } catch (error) {
    if (error !== 'cancel') {
      ElMessage.error('操作失败: ' + error.message)
    }
  }
}

const deleteProduct = async (id) => {
  try {
    await ElMessageBox.confirm('确认删除该RAG产品吗？', '提示', {
      confirmButtonText: '确定',
      cancelButtonText: '取消',
      type: 'warning'
    })
    
    await ragProductConfigAPI.deleteRagProduct(id)
    ElMessage.success(i18n.global.t('删除成功'))
    loadProducts()
  } catch (error) {
    if (error !== 'cancel') {
      ElMessage.error('删除失败: ' + error.message)
    }
  }
}

const resetForm = () => {
  Object.assign(form, createDefaultForm())
  if (formRef.value) {
    formRef.value.clearValidate()
  }
}

const buildRagProductPayload = () => {
  const { llm_provider_config, embedding_provider_config, rerank_provider_config, ...rest } = form
  return {
    ...rest,
    llm_model: undefined,
    llm_provider_config: {
      provider_ref: llm_provider_config.provider_ref || '',
      model: llm_provider_config.model || '',
    },
    embedding_provider_config: {
      provider_ref: embedding_provider_config.provider_ref ?? 'tenant',
      dimension: embedding_provider_config.dimension,
      enabled: embedding_provider_config.enabled !== false,
    },
    rerank_provider_config: {
      provider_ref: rerank_provider_config.provider_ref ?? 'tenant',
      enabled: rerank_provider_config.enabled !== false,
    },
  }
}

const submitForm = async () => {
  try {
    await formRef.value.validate()
    const payload = buildRagProductPayload()
    if (form.id) {
      await ragProductConfigAPI.updateRagProduct(form.id, payload);
      ElMessage.success(i18n.global.t('更新成功'))
    } else {
      await ragProductConfigAPI.createRagProduct(payload);
      ElMessage.success(i18n.global.t('创建成功'))
    }
    
    dialogVisible.value = false
    loadProducts()
  } catch (error) {
    if (error?.message) {
      ElMessage.error('提交失败: ' + error.message)
    }
  }
}

const handleSizeChange = (size) => {
  pagination.pageSize = size
  pagination.page = 1
  loadProducts()
}

const handleCurrentChange = (page) => {
  pagination.page = page
  loadProducts()
}

</script>

<style scoped>
:global(.rag-product-dialog) {
  display: flex;
  flex-direction: column;
  max-height: 90dvh;
}

:global(.rag-product-dialog .el-dialog__body) {
  min-height: 0;
  overflow-y: auto;
}

.rag-product-form :deep(.el-form-item__content) {
  min-width: 0;
}

.rag-product-form :deep(.el-slider) {
  min-width: 0;
}

@media (max-width: 600px) {
  .rag-product-form :deep(.el-form-item) {
    display: block;
  }

  .rag-product-form :deep(.el-form-item__label) {
    justify-content: flex-start;
    width: auto !important;
    height: auto;
    padding: 0 0 8px;
    line-height: 1.5;
  }

  .rag-product-form :deep(.el-form-item__content) {
    margin-left: 0 !important;
  }

  .rag-product-form :deep(.el-divider__text) {
    max-width: calc(100% - 32px);
    white-space: normal;
  }
}

.card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
}

.field-hint {
  width: 100%;
  margin-top: 4px;
  color: #909399;
  font-size: 12px;
  line-height: 1.5;
}

.inference-config-link {
  margin-bottom: 12px;
}

.dialog-footer {
  display: flex;
  justify-content: flex-end;
  gap: 10px;
}
</style>
