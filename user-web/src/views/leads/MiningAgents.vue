<template>
  <div class="lead-mining-agents-page">
    <div class="page-head">
      <div>
        <h2 class="page-title">
          线索发现智能体
        </h2>
        <span class="page-sub">
          一个智能体承载一套完整的发掘配置：判定规则 + 模型/提示词。渠道账号只负责绑定，不重复配置。
        </span>
      </div>
      <el-button
        type="primary"
        @click="openCreate"
      >
        新增智能体
      </el-button>
    </div>

    <el-card shadow="never">
      <el-form
        inline
        label-width="60px"
        @submit.prevent
      >
        <el-form-item label="关键词">
          <el-input
            v-model="keyword"
            placeholder="名称/说明"
            clearable
            style="width: 240px"
            @keyup.enter="fetchList"
          />
        </el-form-item>
        <el-form-item>
          <el-button
            type="primary"
            :loading="loading"
            @click="fetchList"
          >
            查询
          </el-button>
        </el-form-item>
      </el-form>

      <el-table
        v-loading="loading"
        :data="rows"
        border
        stripe
        empty-text="暂无线索发现智能体"
      >
        <el-table-column
          prop="id"
          label="ID"
          width="80"
        />
        <el-table-column
          prop="name"
          label="名称"
          min-width="150"
          show-overflow-tooltip
        />
        <el-table-column
          label="判定关键词"
          min-width="240"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            <div>{{ join(row.keywords) || '—' }}</div>
            <div class="muted">
              语义：{{ join(row.semantic_keywords) || '—' }}
            </div>
          </template>
        </el-table-column>
        <el-table-column
          prop="llm_model"
          label="模型"
          width="150"
        />
        <el-table-column
          label="绑定账号"
          min-width="160"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            {{ boundAccountLabel(row.id) }}
          </template>
        </el-table-column>
        <el-table-column
          label="状态"
          width="110"
        >
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="Number(row.status) === 1 ? 'success' : 'info'"
            >
              {{ Number(row.status) === 1 ? '启用' : '停用' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="操作"
          width="140"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              @click="openEdit(row)"
            >
              编辑
            </el-button>
            <el-button
              link
              type="danger"
              @click="remove(row)"
            >
              删除
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-dialog
      v-model="dialogVisible"
      :title="editing ? '编辑线索发现智能体' : '新增线索发现智能体'"
      width="min(760px, 94vw)"
      top="5vh"
    >
      <el-form
        :model="form"
        label-width="110px"
      >
        <el-form-item
          label="名称"
          required
        >
          <el-input v-model="form.name" />
        </el-form-item>
        <el-form-item label="说明">
          <el-input
            v-model="form.description"
            placeholder="这是给运营看的说明，不进入判定"
          />
        </el-form-item>

        <el-divider content-position="left">
          判定配置
        </el-divider>
        <el-form-item label="关键词">
          <el-input
            v-model="form.keywords"
            type="textarea"
            :rows="3"
            placeholder="逗号分隔，如：约, 成都, 报价, 怎么收费"
          />
          <span class="hint">字面命中即计入证据，命中数进入判定上下文。</span>
        </el-form-item>
        <el-form-item label="语义关键词">
          <el-input
            v-model="form.semantic_keywords"
            type="textarea"
            :rows="3"
            placeholder="逗号分隔，如：想了解价格, 预约到店, 成都本地客户"
          />
          <span class="hint">同义/相关表达，供语义检测器做扩展匹配。</span>
        </el-form-item>
        <el-form-item label="规则描述">
          <el-input
            v-model="form.system_description"
            type="textarea"
            :rows="3"
            placeholder="自然语言描述：什么样的对话算线索"
          />
          <span class="hint">作为 LLM 判定的人读判据，与关键词一起进入判定上下文。</span>
        </el-form-item>
        <el-form-item label="启用判定">
          <el-switch v-model="form.rule_enabled" />
          <span class="hint">关闭后该智能体不产出新线索，历史线索不受影响。</span>
        </el-form-item>

        <el-divider content-position="left">
          模型与人格
        </el-divider>
        <el-form-item label="人设">
          <el-input
            v-model="form.persona"
            type="textarea"
            :rows="3"
            placeholder="留空则使用默认「只识别商机，不参与自动回复」"
          />
        </el-form-item>
        <el-form-item label="系统提示词">
          <el-input
            v-model="form.system_prompt"
            type="textarea"
            :rows="4"
          />
        </el-form-item>
        <el-form-item label="模型">
          <el-select
            v-model="form.llm_model"
            filterable
            default-first-option
            placeholder="选择模型"
            style="width: 100%"
          >
            <el-option
              v-for="item in selectableModels"
              :key="item.value"
              :label="item.label"
              :value="item.value"
              :disabled="item.disabled"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="状态">
          <el-switch
            v-model="form.status"
            :active-value="1"
            :inactive-value="0"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">
          取消
        </el-button>
        <el-button
          type="primary"
          :loading="saving"
          @click="save"
        >
          保存
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { leadMiningAgentApi } from '@/api/leadMiningAgent'
import { channelAccountApi } from '@/api/channelAccount'
import { LlmRoutingApi } from '@/api/llmRouting'

const boundAccounts = ref([])
const modelOptions = ref([])
const selectableModels = computed(() => {
  const selectedModel = String(form.llm_model || '').trim()
  if (!selectedModel || modelOptions.value.some(item => item.value === selectedModel)) return modelOptions.value
  return [...modelOptions.value, { value: selectedModel, label: `${selectedModel}（历史值）`, disabled: true }]
})
const loading = ref(false)
const saving = ref(false)
const rows = ref([])
const keyword = ref('')
const dialogVisible = ref(false)
const editing = ref(false)
const currentId = ref(0)

const form = reactive({
  name: '', description: '', agent_mode: 'passive', avatar: '', greeting: '', persona: '', system_prompt: '',
  llm_model: '', status: 1,
  keywords: '', semantic_keywords: '', system_description: '', rule_enabled: true
})

function emptyForm() {
  Object.assign(form, {
    name: '', description: '', agent_mode: 'passive', avatar: '', greeting: '', persona: '', system_prompt: '',
    llm_model: '', status: 1,
    keywords: '', semantic_keywords: '', system_description: '', rule_enabled: true
  })
}

function join(list) {
  return Array.isArray(list) ? list.join('、') : ''
}

function split(text) {
  return String(text || '').split(/[,，、\n]/).map((s) => s.trim()).filter(Boolean)
}

function boundAccountLabel(agentID) {
  const names = boundAccounts.value
    .filter((a) => Number(a.lead_mining_agent_id) === Number(agentID))
    .map((a) => a.name)
  return names.length ? names.join('、') : '未绑定'
}

async function loadBoundAccounts() {
  try {
    const res = await channelAccountApi.listAccounts()
    boundAccounts.value = Array.isArray(res?.list) ? res.list : (Array.isArray(res) ? res : [])
  } catch {
    boundAccounts.value = []
  }
}

async function fetchList() {
  loading.value = true
  try {
    const res = await leadMiningAgentApi.listAgents({ keyword: keyword.value || undefined })
    rows.value = Array.isArray(res?.list) ? res.list : (Array.isArray(res) ? res : [])
    await loadBoundAccounts()
  } catch (e) {
    ElMessage.error(e?.message || '加载智能体失败')
  } finally {
    loading.value = false
  }
}

function openCreate() {
  editing.value = false
  currentId.value = 0
  emptyForm()
  dialogVisible.value = true
}

function openEdit(row) {
  editing.value = true
  currentId.value = row.id
  Object.assign(form, {
    name: row.name || '',
    description: row.description || '',
    agent_mode: row.agent_mode || 'passive',
    avatar: row.avatar || '',
    greeting: row.greeting || '',
    persona: row.persona || '',
    system_prompt: row.system_prompt || '',
    llm_model: row.llm_model || '',
    status: Number(row.status ?? 1),
    keywords: join(row.keywords),
    semantic_keywords: join(row.semantic_keywords),
    system_description: row.system_description || '',
    rule_enabled: row.rule_enabled !== false
  })
  dialogVisible.value = true
}

async function save() {
  if (!String(form.name || '').trim()) {
    ElMessage.warning('请填写智能体名称')
    return
  }
  saving.value = true
  const payload = {
    name: form.name,
    description: form.description,
    agent_mode: form.agent_mode,
    avatar: form.avatar,
    greeting: form.greeting,
    persona: form.persona,
    system_prompt: form.system_prompt,
    llm_model: form.llm_model,
    status: Number(form.status),
    keywords: split(form.keywords),
    semantic_keywords: split(form.semantic_keywords),
    system_description: form.system_description,
    rule_enabled: !!form.rule_enabled
  }
  try {
    if (editing.value) {
      await leadMiningAgentApi.updateAgent(currentId.value, payload)
    } else {
      await leadMiningAgentApi.createAgent(payload)
    }
    ElMessage.success('保存成功')
    dialogVisible.value = false
    await fetchList()
  } catch (e) {
    ElMessage.error(e?.message || '保存失败')
  } finally {
    saving.value = false
  }
}

async function remove(row) {
  try {
    await ElMessageBox.confirm(
      `确认删除「${row.name}」？绑定该智能体的渠道账号会失去发掘判据。`,
      '操作确认',
      { type: 'warning' }
    )
    await leadMiningAgentApi.deleteAgent(row.id)
    ElMessage.success('删除成功')
    await fetchList()
  } catch (e) {
    if (e !== 'cancel') ElMessage.error(e?.message || '删除失败')
  }
}

async function loadModelOptions() {
  try {
    const res = await LlmRoutingApi.getModelList({ purpose: 'agent' })
    const list = Array.isArray(res?.data) ? res.data : (Array.isArray(res) ? res : [])
    const seen = new Set()
    modelOptions.value = list
      .filter((m) => m && m.enabled && m.model)
      .reduce((acc, m) => {
        const value = String(m.model).trim()
        if (!value || seen.has(value)) return acc
        seen.add(value)
        acc.push({ value, label: m.display_name ? `${value}（${m.display_name}）` : value })
        return acc
      }, [])
  } catch {
    modelOptions.value = []
  }
}

onMounted(() => {
  fetchList()
  loadModelOptions()
})
</script>

<style scoped>
.lead-mining-agents-page { padding: 16px; }
.page-head { display: flex; justify-content: space-between; align-items: center; margin-bottom: 12px; gap: 12px; flex-wrap: wrap; }
.page-title { margin: 0; font-size: 18px; }
.page-sub { color: #909399; font-size: 12px; }
.muted { color: #909399; font-size: 12px; }
.hint { color: #909399; font-size: 12px; margin-left: 8px; }
</style>
