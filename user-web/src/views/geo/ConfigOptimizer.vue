<template>
  <div class="geo-page">
    <el-row :gutter="16">
      <el-col
        :xs="24"
        :lg="14"
      >
        <el-card
          v-loading="loading"
          shadow="never"
          class="form-card"
        >
          <template #header>
            <div class="card-header">
              <span class="card-title">{{ t('menu.geoConfig') }}</span>
              <el-button
                link
                type="primary"
                :loading="saving"
                @click="handleSave"
              >
                <el-icon><Check /></el-icon><span>保存配置</span>
              </el-button>
            </div>
          </template>
          <el-form
            :model="config"
            label-width="100px"
          >
            <el-form-item label="品牌名称">
              <el-input
                v-model="config.brand"
                :placeholder="t('navigationContent.geoDetails.brandExample')"
                clearable
              />
            </el-form-item>
            <el-form-item label="官网域名">
              <el-input
                v-model="config.domain"
                :placeholder="t('navigationContent.geoDetails.domainExample')"
                clearable
              />
            </el-form-item>
            <el-form-item label="品牌描述">
              <el-input
                v-model="config.description"
                type="textarea"
                :rows="3"
                placeholder="品牌简介 / 定位描述"
              />
            </el-form-item>
            <el-form-item label="核心优势">
              <div class="tags-input">
                <el-tag
                  v-for="(tag, i) in config.advantages"
                  :key="i"
                  closable
                  class="tag-item"
                  @close="config.advantages.splice(i, 1)"
                >
                  {{ tag }}
                </el-tag>
                <el-input
                  v-if="advInputVisible"
                  ref="advInputRef"
                  v-model="advInputValue"
                  size="small"
                  class="tag-input"
                  @keyup.enter="addTag(config.advantages)"
                  @blur="onBlurAddTag('adv')"
                />
                <el-button
                  v-else
                  size="small"
                  class="tag-add"
                  @click="showAdvInput"
                >
                  + 优势
                </el-button>
              </div>
            </el-form-item>
            <el-form-item label="竞品">
              <div class="tags-input">
                <el-tag
                  v-for="(tag, i) in config.competitors"
                  :key="i"
                  closable
                  type="warning"
                  class="tag-item"
                  @close="config.competitors.splice(i, 1)"
                >
                  {{ tag }}
                </el-tag>
                <el-input
                  v-if="compInputVisible"
                  ref="compInputRef"
                  v-model="compInputValue"
                  size="small"
                  class="tag-input"
                  @keyup.enter="addTag(config.competitors, 'comp')"
                  @blur="onBlurAddTag('comp')"
                />
                <el-button
                  v-else
                  size="small"
                  class="tag-add"
                  @click="showCompInput"
                >
                  + 竞品
                </el-button>
              </div>
            </el-form-item>
            <el-form-item label="负面种子词">
              <div class="tags-input">
                <el-tag
                  v-for="(tag, i) in config.negative_keywords"
                  :key="i"
                  closable
                  type="danger"
                  class="tag-item"
                  @close="config.negative_keywords.splice(i, 1)"
                >
                  {{ tag }}
                </el-tag>
                <el-input
                  v-if="negInputVisible"
                  ref="negInputRef"
                  v-model="negInputValue"
                  size="small"
                  class="tag-input"
                  placeholder="回车添加"
                  @keyup.enter="addTag(config.negative_keywords, 'neg')"
                  @blur="onBlurAddTag('neg')"
                />
                <el-button
                  v-else
                  size="small"
                  class="tag-add"
                  @click="showNegInput"
                >
                  + 负面词
                </el-button>
              </div>
            </el-form-item>
            <el-divider content-position="left">
              产品叙事（官网六问）
            </el-divider>
            <div class="brief-hint">
              这里填的是“AI 能不能直接回答”的事实：是什么产品、核心功能、适合谁、和上一代/竞品差在哪、最新版本。内容生成、改写与 Schema 都会引用这些字段。
            </div>
            <el-form-item label="产品类别">
              <el-input
                v-model="config.product_category"
                placeholder="如：AI 销售与智能客服平台 / SCRM 系统"
                clearable
              />
            </el-form-item>
            <el-form-item label="目标人群">
              <el-input
                v-model="config.target_audience"
                placeholder="如：需要私域增长的中小企业、销售团队、运营负责人"
                clearable
              />
            </el-form-item>
            <el-form-item label="核心功能">
              <el-input
                v-model="config.key_features"
                type="textarea"
                :rows="2"
                placeholder="如：AI 销售引擎、RAG 知识库、SOP 流程、13 渠道接入（用顿号或换行分隔）"
              />
            </el-form-item>
            <el-form-item label="代际/竞品差异">
              <el-input
                v-model="config.generation_note"
                type="textarea"
                :rows="2"
                placeholder="如：相比上一代增加了多模型验证；相比竞品强调本地部署、数据不出域"
              />
            </el-form-item>
            <el-form-item label="当前版本">
              <el-input
                v-model="config.version_label"
                placeholder="如：v2.5（2026-11 更新）"
                clearable
              />
            </el-form-item>
            <el-form-item label="默认生成模型">
              <el-select
                v-model="config.default_model"
                style="width: 100%"
              >
                <el-option
                  v-for="m in modelOptions"
                  :key="m.value"
                  :label="m.label"
                  :value="m.value"
                />
              </el-select>
            </el-form-item>
            <el-form-item label="验证模型">
              <el-select
                v-model="config.verify_models"
                multiple
                collapse-tags
                collapse-tags-tooltip
                style="width: 100%"
              >
                <el-option
                  v-for="m in modelOptions"
                  :key="m.value"
                  :label="m.label"
                  :value="m.value"
                />
              </el-select>
            </el-form-item>
            <el-form-item>
              <el-button
                type="success"
                :loading="optimizing"
                @click="handleOptimize"
              >
                <el-icon><MagicStick /></el-icon><span>优化配置</span>
              </el-button>
            </el-form-item>
          </el-form>
        </el-card>
      </el-col>

      
      <el-col
        :xs="24"
        :lg="10"
      >
        <el-card
          shadow="never"
          class="suggest-card"
        >
          <template #header>
            <span class="card-title">优化建议</span>
          </template>
          <div v-loading="optimizing">
            <el-empty
              v-if="!suggestions.length && !optimizing"
              description="点击「优化配置」生成建议"
              :image-size="60"
            />
            <div
              v-else
              class="suggest-list"
            >
              <div
                v-for="(s, i) in suggestions"
                :key="i"
                class="suggest-item"
              >
                <div class="suggest-item-title">
                  <el-tag
                    size="small"
                    :type="priorityType(s.priority)"
                  >
                    {{ s.priority || '中' }}
                  </el-tag>
                  <span>{{ s.title }}</span>
                </div>
                <div class="suggest-item-desc">
                  {{ s.description }}
                </div>
              </div>
            </div>
          </div>
        </el-card>
      </el-col>
    </el-row>
  </div>
</template>

<script setup>
import { ref, reactive, onMounted, nextTick } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage } from 'element-plus'
import { Check, MagicStick } from '@element-plus/icons-vue'
import { geoApi } from '@/api/geo'
import { http } from '@/utils/request'
import { isUserReportedError } from '@/utils/errorReporting'

const { t } = useI18n()
const modelOptions = ref([])

const loadModelOptions = async () => {
  try {
    const res = await http.get('/api/llm/models')
    const list = Array.isArray(res) ? res : (res?.list || res?.items || res?.data || [])
    const options = list
      .filter((m) => {
        if (!m || m.enabled === false) return false
        if (m.vendor === 'local')
          return false;
        const url = (m.base_url || m.baseURL || '').toLowerCase()
        if (url.includes('127.0.0.1') || url.includes('localhost') || url.includes('0.0.0.0')) return false
        return true
      })
      .map((m) => ({
        label: `${m.display_name || m.name} (${m.model || m.name})`,
        value: m.name
      }))
    // /api/llm/models 会把同名的 self/platform provider 同时返回；
    // 下拉框按 value 去重，避免同一个模型出现两次、选中项看起来跳动。
    const seen = new Set()
    modelOptions.value = options.filter((o) => {
      if (seen.has(o.value)) return false
      seen.add(o.value)
      return true
    })
    if (options.length) {
      if (!config.default_model || !options.some((o) => o.value === config.default_model)) {
        config.default_model = options[0].value
      }
      if (Array.isArray(config.verify_models)) {
        config.verify_models = config.verify_models.filter((v) =>
          options.some((o) => o.value === v)
        )
      }
      if (!config.verify_models.length) {
        config.verify_models = [options[0].value]
      }
    }
  } catch (e) {
    console.warn('加载可用模型列表失败:', e.message)
  }
}

const config = reactive({
  brand: '',
  description: '',
  domain: '',
  advantages: [],
  competitors: [],
  negative_keywords: [],
  default_model: '',
  verify_models: [],
  product_category: '',
  target_audience: '',
  key_features: '',
  generation_note: '',
  version_label: ''
})

const loading = ref(false)
const saving = ref(false)
const optimizing = ref(false)
const suggestions = ref([])

const advInputVisible = ref(false)
const advInputValue = ref('')
const advInputRef = ref(null)
const compInputVisible = ref(false)
const compInputValue = ref('')
const compInputRef = ref(null)
const negInputVisible = ref(false)
const negInputValue = ref('')
const negInputRef = ref(null)

const priorityType = (p) => {
  const map = { 高: 'danger', 中: 'warning', 低: 'success' }
  return map[p] || 'warning'
}

const showAdvInput = () => {
  advInputVisible.value = true
  nextTick(() => advInputRef.value?.focus?.())
}
const showCompInput = () => {
  compInputVisible.value = true
  nextTick(() => compInputRef.value?.focus?.())
}
const addTag = (arr, type = 'adv') => {
  const visible = type === 'comp' ? compInputVisible : (type === 'neg' ? negInputVisible : advInputVisible)
  const value = type === 'comp' ? compInputValue : (type === 'neg' ? negInputValue : advInputValue)
  const v = value.value.trim()
  if (v && !arr.includes(v)) arr.push(v)
  value.value = ''
  visible.value = false
}

const showNegInput = () => {
  negInputVisible.value = true
  nextTick(() => negInputRef.value?.focus?.())
}
const onBlurAddTag = (type = 'adv') => {
  const arr = type === 'comp' ? config.competitors : (type === 'neg' ? config.negative_keywords : config.advantages)
  setTimeout(() => addTag(arr, type), 100)
};

const splitCN = (s) => String(s || '').split(/[、,，]/).map((x) => x.trim()).filter(Boolean)

const isValidDomain = (value) => {
  const domain = String(value || '').trim().toLowerCase().replace(/\.$/, '')
  if (!domain || domain.length > 253 || /[\s\\/?#@:]/.test(domain)) return false
  const labels = domain.split('.')
  if (labels.length < 2) return false
  const tld = labels[labels.length - 1]
  if (!/^[a-z]{2,63}$/.test(tld)) return false
  return labels.every((label) => /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(label))
}

const loadConfig = async () => {
  loading.value = true
  try {
    const res = await geoApi.getConfig()
    config.brand = res?.brand_name || ''
    config.description = res?.brand_description || ''
    config.domain = res?.domain || ''
    config.advantages = splitCN(res?.advantages);
    config.competitors = splitCN(res?.competitors)
    config.negative_keywords = splitCN(res?.negative_keywords)
    config.default_model = res?.default_model || config.default_model || modelOptions.value?.[0]?.value || ''
    const verifyFromDB = splitCN(res?.verify_models)
    config.verify_models = verifyFromDB.length
      ? verifyFromDB
      : (config.verify_models.length ? config.verify_models : (modelOptions.value?.[0] ? [modelOptions.value[0].value] : []))
    config.product_category = res?.product_category || ''
    config.target_audience = res?.target_audience || ''
    config.key_features = res?.key_features || ''
    config.generation_note = res?.generation_note || ''
    config.version_label = res?.version_label || ''
  } catch (e) {
    if (!isUserReportedError(e)) ElMessage.error(e.message || '配置加载失败')
  } finally {
    loading.value = false
  }
}

const handleSave = async () => {
  if (saving.value) return
  const brand = config.brand.trim()
  if (!brand) {
    ElMessage.warning('请填写品牌名称')
    return
  }
  const domain = config.domain.trim()
  if (domain && !isValidDomain(domain)) {
    ElMessage.warning('请输入有效的官网域名，如 example.com（不含协议、端口或路径）')
    return
  }
  saving.value = true
  try {
    await geoApi.updateConfig({
      brand,
      brand_description: config.description,
      domain,
      advantages: config.advantages.join('、'),
      competitors: config.competitors,
      negative_keywords: config.negative_keywords,
      default_model: config.default_model,
      verify_models: config.verify_models,
      product_category: config.product_category,
      target_audience: config.target_audience,
      key_features: config.key_features,
      generation_note: config.generation_note,
      version_label: config.version_label
    })
    ElMessage.success('配置已保存')
  } catch (e) {
    if (!isUserReportedError(e)) ElMessage.error(e.message || '配置保存失败')
  } finally {
    saving.value = false
  }
}

const handleOptimize = async () => {
  if (optimizing.value) return
  const brand = config.brand.trim()
  if (!brand) {
    ElMessage.warning('请先填写品牌名称，再生成优化建议')
    return
  }
  optimizing.value = true
  try {
    const res = await geoApi.optimizeConfig({
      brand_name: brand,
      advantages: config.advantages.join('、'),
      competitors: config.competitors
    })
    const raw = res?.suggestions
    if (Array.isArray(raw) && raw.length) {
      suggestions.value = raw
    } else {
      // 后端实际返回 recommended_versions（版本方案），不是 suggestions。
      // 之前直接取 suggestions 会渲染出 3 张只有「中」标签的空卡片。
      suggestions.value = (res?.recommended_versions || []).map((v) => ({
        priority: '方案',
        title: v.version_name || v.brand || '优化方案',
        description: [v.brand, v.advantages, v.reason].filter(Boolean).join('｜')
      }))
    }
    const effects = res?.expected_effects || {}
    ElMessage.success(effects.geo_friendliness || res?.summary || '配置优化建议已生成')
  } catch (e) {
    if (!isUserReportedError(e)) ElMessage.error(e.message || '配置优化失败')
  } finally {
    optimizing.value = false
  }
}

onMounted(async () => {
  await loadModelOptions()
  await loadConfig()
})
</script>

<style lang="scss" scoped>
.geo-page {
  padding: $spacing-lg 24px;
}
.page-header h2 {
  margin: 0 0 6px;
  font-size: $font-size-extra-large;
  font-weight: 700;
  color: $text-primary;
}
.page-header .sub {
  margin: 0 0 16px;
  color: $info-color;
  font-size: $font-size-small;
}
.brief-hint {
  margin: 0 0 12px;
  padding: 8px 12px;
  color: $info-color;
  font-size: $font-size-small;
  line-height: 1.6;
  background: rgba(64, 158, 255, 0.06);
  border-radius: 6px;
}
.form-card,
.suggest-card {
  border: 1px solid $border-base;
  border-radius: 10px;
}
.card-title {
  font-weight: 600;
  color: $text-primary;
}
.card-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.tags-input {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: $spacing-sm;
}
.tag-item {
  margin: 0;
}
.tag-input {
  width: 120px;
}
.suggest-list {
  display: flex;
  flex-direction: column;
  gap: $spacing-md;
}
.suggest-item {
  padding: $spacing-md;
  border-radius: 8px;
  background: $bg-color-page;
  border: 1px solid $border-base;
}
.suggest-item-title {
  display: flex;
  align-items: center;
  gap: $spacing-sm;
  font-weight: 600;
  color: $text-primary;
  margin-bottom: $spacing-sm;
}
.suggest-item-desc {
  font-size: $font-size-small;
  color: $text-regular;
  line-height: 1.6;
}
</style>
