<template>
  <div class="chat-channel-form-page">
    <el-card
      class="header-card"
      shadow="never"
    >
      <div class="header-content">
        <h2>{{ $t('编辑客服渠道') }}</h2>
        <el-button @click="goBack">
          {{ $t('返回') }}
        </el-button>
      </div>
    </el-card>

    <el-card
      v-loading="loading"
      shadow="never"
    >
      <template v-if="loadError">
        <el-alert
          :title="loadError"
          type="error"
          :closable="false"
        />
        <el-button @click="loadDetail">
          {{ $t('重试') }}
        </el-button>
      </template>
      <el-form
        v-else-if="form.channel_id && !loading"
        ref="formRef"
        :model="form"
        :disabled="saving"
        :rules="rules"
        label-width="140px"
        style="max-width: 720px"
      >
        <el-form-item :label="$t('渠道 ID')">
          <code class="readonly">{{ form.channel_id }}</code>
        </el-form-item>
        <el-form-item label="AppKey">
          <code class="readonly">{{ form.app_key }}</code>
          <span class="form-tip">需更换请到列表"轮换 Key"</span>
        </el-form-item>
        <el-form-item
          :label="$t('渠道名称')"
          prop="channel_name"
        >
          <el-input
            v-model="form.channel_name"
            maxlength="100"
            show-word-limit
          />
        </el-form-item>
        <el-form-item
          :label="$t('允许的 origin')"
          prop="allowed_origins_text"
        >
          <el-input
            v-model="originsText"
            type="textarea"
            :rows="4"
            :placeholder="$t('一行一个 origin')"
          />
        </el-form-item>
        <el-form-item :label="$t('状态')">
          <el-radio-group v-model="form.status">
            <el-radio value="active">
              {{ $t('启用') }}
            </el-radio>
            <el-radio value="disabled">
              {{ $t('禁用') }}
            </el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item :label="$t('欢迎语')">
          <el-input
            v-model="form.welcome_message"
            type="textarea"
            :rows="3"
            maxlength="500"
            show-word-limit
          />
        </el-form-item>
        <el-form-item :label="$t('浮标颜色')">
          <el-color-picker v-model="form.widget_color" />
        </el-form-item>
        <el-form-item :label="$t('浮标位置')">
          <el-radio-group v-model="form.widget_position">
            <el-radio value="bottom-right">
              {{ $t('右下角') }}
            </el-radio>
            <el-radio value="bottom-left">
              {{ $t('左下角') }}
            </el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item :label="$t('窗口标题')">
          <el-input
            v-model="form.widget_title"
            maxlength="50"
          />
        </el-form-item>
        <el-form-item :label="$t('AI 自动回复')">
          <el-switch v-model="form.auto_assign" />
        </el-form-item>
        <el-form-item :label="$t('AI 置信度阈值')">
          <el-input-number
            v-model="form.confidence_threshold"
            :min="0"
            :max="1"
            :step="0.05"
            :precision="2"
          />
        </el-form-item>
        <el-form-item :label="$t('默认智能体')">
          <el-select
            v-model="form.default_agent_id"
            placeholder="选择渠道默认智能体（无则留空）"
            clearable
            filterable
            style="width: 100%"
            :loading="loadingAgents"
          >
            <el-option
              v-for="a in enabledAgents"
              :key="a.id"
              :label="`[${a.agent_code || '#' + a.id}] ${a.name}`"
              :value="a.id"
            >
              <div style="display: flex; justify-content: space-between; align-items: center">
                <span>{{ a.name }}</span>
                <el-tag
                  size="small"
                  type="info"
                >
                  {{ getAgentTypeLabel(a.agent_type) }}
                </el-tag>
              </div>
            </el-option>
          </el-select>
          <div class="form-tip">
            修改账号默认智能体，保留群组绑定
          </div>
        </el-form-item>
        <el-form-item
          :label="$t('目标语言')"
          prop="target_language"
        >
          <el-select
            v-model="form.target_language"
            :placeholder="$t('请选择目标语言')"
            clearable
            style="width: 100%"
          >
            <el-option
              v-for="lang in targetLanguageOptions"
              :key="lang.value"
              :label="lang.label"
              :value="lang.value"
            />
          </el-select>
          <div class="form-tip">
            渠道对外输出语言，覆盖智能体配置。空表示跟随智能体配置。
          </div>
        </el-form-item>
        <el-form-item>
          <el-button
            type="primary"
            :loading="saving"
            @click="onSubmit"
          >
            {{ $t('保存') }}
          </el-button>
          <el-button @click="goBack">
            {{ $t('取消') }}
          </el-button>
        </el-form-item>
      </el-form>
    </el-card>
  </div>
</template>

<script setup>
import i18n from '@/i18n'

import { ref, watch, onUnmounted } from 'vue'
import { useRoute } from 'vue-router'
import { useListEditor } from '@/composables/useListEditor'
import { ElMessage } from 'element-plus'
import { getChannel, updateChannel } from '@/api/chatChannel'
import { listEnabledAgents } from '@/api/aiAgent'
import { filterGeneralAiAgents } from '@/constants/aiAgentType'
import { listBindings, createBinding, updateBinding, deleteBinding } from '@/api/channelAgentBinding'
import { TARGET_LANGUAGE_OPTIONS } from '@/constants/languages'

const route = useRoute()
const { close: goBack, markChanged } = useListEditor('/chatChannel/list')
const formRef = ref()
const loading = ref(false)
const saving = ref(false)
const originsText = ref('')
const targetLanguageOptions = TARGET_LANGUAGE_OPTIONS

const enabledAgents = ref([]);
const loadingAgents = ref(false)
const initialBinding = ref(null)
const loadError = ref('')
let detailRevision = 0

const getAgentTypeLabel = (type) => {
  const map = { sales: '销售', customer_service: '客服', hybrid: '混合' }
  return map[type] || type || '-'
}

const form = ref({
  channel_id: '',
  app_key: '',
  channel_name: '',
  status: 'active',
  welcome_message: '',
  widget_color: '#1989fa',
  widget_position: 'bottom-right',
  widget_title: '在线客服',
  auto_assign: true,
  confidence_threshold: 0.70,
  target_language: '',
  default_agent_id: null
})

const rules = {
  channel_name: [{ required: true, whitespace: true, message: i18n.global.t('请输入渠道名称'), trigger: 'blur' }]
}

const loadDetail = async () => {
  const revision = ++detailRevision
  const channelId = route.params.id
  if (!channelId) return
  loading.value = true
  loadError.value = ''
  initialBinding.value = null
  originsText.value = ''
  form.value.channel_id = ''
  loadingAgents.value = true
  try {
    const channel = await getChannel(channelId)
    if (revision !== detailRevision) return
    if (!channel?.channel_id || ![channel.channel_id, String(channel.id)].includes(channelId)) throw new Error('渠道详情与地址不匹配')
    const [agents, bindings] = await Promise.all([
      listEnabledAgents(),
      listBindings({ channel_type: 'web_embed', account_id: channel.channel_id })
    ])
    if (revision !== detailRevision) return
    const options = Array.isArray(agents) ? agents : agents?.list ?? agents?.items
    const rows = Array.isArray(bindings) ? bindings : bindings?.list ?? bindings?.items
    if (!Array.isArray(rows) || !Array.isArray(options)) throw new Error('默认智能体加载失败')
    enabledAgents.value = filterGeneralAiAgents(options)
    initialBinding.value = rows.find(binding => !binding.chat_id) ?? null
    form.value = {
      ...channel,
      target_language: channel.target_language || '',
      default_agent_id: initialBinding.value?.agent_id ?? null
    }
    const origins = channel.allowed_origins || ''
    originsText.value = (Array.isArray(origins) ? origins : origins.split(/[,;\s]+/)).filter(Boolean).join('\n')
  } catch (err) {
    if (revision === detailRevision) loadError.value = err?.message || i18n.global.t('加载失败')
  } finally {
    if (revision === detailRevision) {
      loading.value = false
      loadingAgents.value = false
    }
  }
}

const syncDefaultAgentBinding = async (channelId, agentId, binding) => {
  if ((binding?.agent_id ?? null) === agentId) return
  if (binding && !binding.id) throw new Error('缺少绑定编号')
  if (!agentId) return deleteBinding(binding.id)
  const payload = { channel_type: 'web_embed', account_id: channelId, agent_id: agentId, enabled: true }
  if (binding) return updateBinding(binding.id, payload)
  return createBinding({ ...payload, is_primary: true })
}

const onSubmit = async () => {
  if (loading.value || saving.value || loadError.value || !formRef.value) return
  const revision = detailRevision
  try {
    await formRef.value.validate()
  } catch {
    return;
  }
  if (revision !== detailRevision || saving.value) return
  const channelId = form.value.channel_id
  const agentId = form.value.default_agent_id || null
  const binding = initialBinding.value
  saving.value = true
  try {
    const payload = {
      channel_name: form.value.channel_name.trim(),
      status: form.value.status,
      allowed_origins: originsText.value.split('\n').map(s => s.trim()).filter(Boolean),
      welcome_message: form.value.welcome_message,
      widget_color: form.value.widget_color,
      widget_position: form.value.widget_position,
      widget_title: form.value.widget_title,
      auto_assign: form.value.auto_assign,
      confidence_threshold: form.value.confidence_threshold,
      target_language: form.value.target_language || ''
    }
    await updateChannel(channelId, payload)
    markChanged()
    try {
      await syncDefaultAgentBinding(channelId, agentId, binding)
    } catch (bindErr) {
      ElMessage.warning('渠道已更新，但默认智能体绑定同步失败：' + (bindErr?.message || '未知错误'))
      return
    }
    if (revision !== detailRevision) return
    ElMessage.success(i18n.global.t('已保存'))
    goBack()
  } catch (err) {
    ElMessage.error('保存失败：' + (err?.message || err))
  } finally {
    saving.value = false
  }
}


watch(() => route.params.id, loadDetail, { immediate: true })
onUnmounted(() => { detailRevision += 1 })
</script>

<style scoped>
.chat-channel-form-page {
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
  margin: 0;
  font-size: 20px;
}
.readonly {
  font-family: 'SF Mono', Monaco, Consolas, monospace;
  font-size: 13px;
  background: #f5f7fa;
  padding: 4px 8px;
  border-radius: 3px;
  user-select: all;
}
.form-tip {
  margin-left: 12px;
  font-size: 12px;
  color: #909399;
}
</style>
