<template>
  <div class="geo-page">
    <div
      class="p-4"
      style="display:flex; gap:16px; min-height:calc(100vh - 180px)"
    >
      <el-card style="width:260px; flex-shrink:0">
        <template #header>
          <div class="flex items-center justify-between">
            <span class="font-bold">Workflow 模板</span>
            <el-button
              size="small"
              type="primary"
              :disabled="busy"
              @click="onNewWorkflow"
            >
              新建
            </el-button>
          </div>
        </template>
        <div
          v-loading="workflowLoading"
          class="space-y-2"
        >
          <el-empty
            v-if="!workflowLoading && workflows.length === 0"
            description="暂无工作流模板"
            :image-size="60"
          />
          <button
            v-for="w in workflows"
            :key="w.id || w.name"
            class="workflow-item"
            type="button"
            :disabled="busy"
            :class="{ active: currentWorkflow?.id === w.id }"
            @click="selectWorkflow(w)"
          >
            <span class="font-medium">
              {{ w.name }}
            </span>
            <span class="text-xs text-gray-500">
              {{ w.description || `${(w.steps || []).length} 个步骤` }}
            </span>
          </button>
        </div>
      </el-card>

    
      <div style="flex:1; min-width:0; display:flex; flex-direction:column; gap:16px">
        <el-card style="flex:1">
          <template #header>
            <div class="flex items-center justify-between">
              <div class="flex items-center gap-3">
                <span class="font-bold">工作流：{{ currentWorkflow?.name || '未选择' }}</span>
                <el-input
                  v-if="currentWorkflow"
                  v-model="wfName"
                  :disabled="busy"
                  placeholder="工作流名称"
                  size="small"
                  style="width:200px"
                />
              </div>
              <div class="flex items-center gap-2">
                <el-button
                  size="small"
                  :disabled="!currentWorkflow || busy"
                  :loading="saving"
                  @click="onSaveWorkflow"
                >
                  保存
                </el-button>
                <el-button
                  size="small"
                  type="danger"
                  plain
                  :disabled="!currentWorkflow?.id || busy"
                  @click="onDeleteWorkflow"
                >
                  删除
                </el-button>
                <el-button
                  size="small"
                  type="primary"
                  :disabled="!currentWorkflow || busy"
                  :loading="running"
                  @click="onRunNow"
                >
                  Run Now
                </el-button>
              </div>
            </div>
          </template>

        
          <div
            class="steps-container"
            :inert="busy || !currentWorkflow"
          >
            <div
              v-for="(step, idx) in steps"
              :key="idx"
              class="step-block"
              :class="'step-' + step.type"
            >
              <div class="step-index">
                {{ idx + 1 }}
              </div>
              <div class="step-body">
                <div class="step-title">
                  <el-tag
                    v-if="stepMeta(step.type, 'kind') === 'control'"
                    size="small"
                    type="info"
                    effect="plain"
                    style="margin-right:6px"
                  >
                    {{ stepMeta(step.type, 'label') }}
                  </el-tag>
                  <!-- 兜底不能用空串：stepMeta 对 STEP_TYPES 之外的陈旧 step.type 返回 undefined，
                     `undefined || ''` 会把空串传给 el-tag 的 type，触发 prop 校验告警并回落到
                     default(primary)。合法集合为 primary/success/info/warning/danger，中性用 info。 -->
                  <el-tag
                    v-else
                    size="small"
                    :type="stepMeta(step.type, 'color') || 'info'"
                    effect="light"
                    style="margin-right:6px"
                  >
                    {{ stepMeta(step.type, 'label') }}
                  </el-tag>
                  <el-input
                    v-model="step.name"
                    size="small"
                    placeholder="步骤名称"
                    style="width:200px"
                  />
                </div>
                <div class="step-config">
                  <template v-if="step.type === 'trigger'">
                    <el-tag
                      size="small"
                      type="info"
                    >
                      工作流入口节点，接收触发事件
                    </el-tag>
                  </template>
                  <template v-else-if="step.type === 'end'">
                    <el-tag
                      size="small"
                      type="info"
                    >
                      工作流结束节点，输出最终结果
                    </el-tag>
                  </template>
                  <template v-else-if="step.type === 'decision'">
                    <div class="flex gap-2 items-center">
                      <el-input
                        v-model="step.condition"
                        size="small"
                        placeholder="条件表达式，如 意向识别==high"
                        style="flex:1"
                      />
                      <el-input
                        v-model="step.jump_to"
                        size="small"
                        placeholder="跳转至步骤名"
                        style="width:160px"
                      />
                    </div>
                  </template>
                  <template v-else-if="step.type === 'action'">
                    <el-tag
                      size="small"
                      type="info"
                    >
                      通用动作节点 — 如需实际执行，请改为具体执行器类型
                    </el-tag>
                  </template>

                
                  <template v-else-if="step.type === 'content_generate'">
                    <div class="flex gap-2 flex-wrap">
                      <el-input
                        v-model="step.topic"
                        size="small"
                        placeholder="文章主题"
                        style="flex:1;min-width:140px"
                      />
                      <el-input
                        v-model="step.keyword"
                        size="small"
                        placeholder="目标关键词"
                        style="width:160px"
                      />
                      <el-input
                        v-model="step.brand"
                        size="small"
                        placeholder="品牌名"
                        style="width:140px"
                      />
                      <el-input
                        v-model="step.platform"
                        size="small"
                        placeholder="发布平台"
                        style="width:140px"
                      />
                    </div>
                    <el-input
                      v-model="step.advantages"
                      size="small"
                      placeholder="核心卖点，逗号分隔"
                      class="mt-2"
                    />
                  </template>
                  <template v-else-if="step.type === 'content_score'">
                    <div class="flex gap-2 items-center">
                      <span class="text-xs text-gray-500">最低分数：</span>
                      <el-input-number
                        v-model="step.min_score"
                        :min="1"
                        :max="100"
                        size="small"
                        style="width:100px"
                      />
                      <el-input
                        v-model="step.brand"
                        size="small"
                        placeholder="品牌名"
                        style="width:160px"
                      />
                    </div>
                  </template>
                  <template v-else-if="step.type === 'eeat_enhance'">
                    <el-input
                      v-model="step.brand"
                      size="small"
                      placeholder="品牌名"
                      style="width:200px"
                    />
                    <span class="text-xs text-gray-500 ml-2">自动从上一步结果提取内容进行 EEAT 增强</span>
                  </template>
                  <template v-else-if="step.type === 'fact_density_enhance'">
                    <div class="flex gap-2 items-center">
                      <span class="text-xs text-gray-500">目标密度：</span>
                      <el-slider
                        v-model="step.target_density"
                        :min="0.1"
                        :max="1.0"
                        :step="0.05"
                        style="flex:1"
                      />
                    </div>
                  </template>
                  <template v-else-if="step.type === 'verify'">
                    <div class="flex gap-2 flex-wrap">
                      <el-input
                        v-model="step.brand"
                        size="small"
                        placeholder="要验证的品牌"
                        style="width:180px"
                      />
                    </div>
                    <div class="text-xs text-gray-500 mt-1">
                      使用多轮 LLM 查询验证品牌在搜索结果中的提及率
                    </div>
                  </template>
                  <template v-else-if="step.type === 'query_probe'">
                    <div class="flex gap-2 flex-wrap">
                      <el-input
                        v-model="step.keyword"
                        size="small"
                        placeholder="探针关键词"
                        style="flex:1;min-width:160px"
                      />
                      <el-select
                        v-model="step.engine"
                        size="small"
                        placeholder="引擎"
                        style="width:140px"
                      >
                        <el-option
                          label="Qwen"
                          value="qwen"
                        />
                        <el-option
                          label="DeepSeek"
                          value="deepseek"
                        />
                        <el-option
                          label="SenseNova"
                          value="sensenova"
                        />
                        <el-option
                          label="Doubao"
                          value="doubao"
                        />
                      </el-select>
                    </div>
                  </template>
                  <template v-else-if="step.type === 'source_attribution'">
                    <el-tag
                      size="small"
                      type="info"
                    >
                      自动分析上一步内容的信源来源并标注
                    </el-tag>
                  </template>
                  <template v-else-if="step.type === 'content_gap_fill'">
                    <el-input
                      v-model="step.keyword"
                      size="small"
                      placeholder="补全目标关键词"
                      style="width:240px"
                    />
                  </template>
                  <template v-else-if="step.type === 'capture_lead'">
                    <el-tag
                      size="small"
                      type="info"
                    >
                      自动从搜索/对话中捕获潜在客户线索
                    </el-tag>
                  </template>
                  <template v-else>
                    <div class="text-xs text-gray-400">
                      未知步骤类型：{{ step.type }}
                    </div>
                  </template>
                </div>
              </div>
              <div class="step-actions">
                <el-button
                  size="small"
                  circle
                  :disabled="idx === 0"
                  @click="moveStep(idx, -1)"
                >
                  ↑
                </el-button>
                <el-button
                  size="small"
                  circle
                  :disabled="idx === steps.length - 1"
                  @click="moveStep(idx, 1)"
                >
                  ↓
                </el-button>
                <el-button
                  size="small"
                  circle
                  type="danger"
                  plain
                  @click="removeStep(idx)"
                >
                  ×
                </el-button>
              </div>
            </div>

            <div class="mt-4">
              <div class="text-xs text-gray-500 mb-1">
                控制节点：
              </div>
              <div class="flex gap-2 flex-wrap mb-2">
                <template
                  v-for="(t, k) in STEP_TYPES"
                  :key="'c-'+k"
                >
                  <el-button
                    v-if="t.kind==='control'"
                    size="small"
                    plain
                    :disabled="busy || !currentWorkflow"
                    @click="addStep(k)"
                  >
                    + {{ t.label }}
                  </el-button>
                </template>
              </div>
              <div class="text-xs text-gray-500 mb-1">
                执行器节点：
              </div>
              <div class="flex gap-2 flex-wrap">
                <template
                  v-for="(t, k) in STEP_TYPES"
                  :key="'e-'+k"
                >
                  <el-button
                    v-if="t.kind==='executor'"
                    size="small"
                    plain
                    :disabled="busy || !currentWorkflow"
                    @click="addStep(k)"
                  >
                    + {{ t.label }}
                  </el-button>
                </template>
              </div>
            </div>
          </div>
        </el-card>

      
        <el-card>
          <template #header>
            <span class="font-bold">执行监控</span>
          </template>
          <div v-if="lastExecution">
            <strong>本次执行 · {{ execStatusLabel(lastExecution.status) }}</strong>
            <p v-if="lastExecution.error">
              {{ lastExecution.error }}
            </p>
            <p
              v-for="(step, index) in lastExecution.result"
              :key="index"
            >
              {{ step.step_name || step.step_type }} · {{ execStatusLabel(step.status) }} {{ step.error || step.result }}
            </p>
          </div>
          <el-table
            v-loading="execLoading"
            :data="executions"
            size="small"
          >
            <el-table-column
              prop="id"
              label="ID"
              width="80"
            />
            <el-table-column
              prop="workflow_name"
              label="Workflow"
              width="160"
            />
            <el-table-column
              prop="status"
              label="状态"
              width="120"
            >
              <template #default="{ row }">
                <el-tag
                  :type="execStatusType(row.status)"
                  size="small"
                >
                  {{ execStatusLabel(row.status) }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column
              prop="error"
              label="错误信息"
              min-width="160"
              show-overflow-tooltip
            />
            <el-table-column
              prop="current_step"
              label="当前步骤"
              width="140"
            />
            <el-table-column
              prop="progress"
              label="进度"
              width="160"
            >
              <template #default="{ row }">
                <el-progress
                  :percentage="row.progress || (row.status === 'success' ? 100 : 0)"
                  :status="row.status === 'failed' ? 'exception' : undefined"
                  size="small"
                />
              </template>
            </el-table-column>
            <el-table-column
              prop="started_at"
              label="开始时间"
              width="180"
            >
              <template #default="{ row }">
                {{ fmtTime(row.started_at) }}
              </template>
            </el-table-column>
            <el-table-column
              prop="finished_at"
              label="结束时间"
              width="180"
            >
              <template #default="{ row }">
                {{ fmtTime(row.finished_at || row.completed_at) }}
              </template>
            </el-table-column>
          </el-table>
        </el-card>
      </div>
    </div>
  </div>
</template>

<script setup>
import { computed, ref, onMounted } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { listWorkflows, saveWorkflow, updateWorkflow, deleteWorkflow, runWorkflow, listWorkflowExecutions } from '@/api/geoEntity.js'
import { isUserReportedError } from '@/utils/errorReporting'
import { fmtTime } from '@/utils/time'

const STEP_TYPES = {
  trigger:  { label: '触发器',     kind: 'control', default: {} },
  action:   { label: '动作步骤',   kind: 'control', default: {} },
  decision: { label: '条件分支',   kind: 'control', default: { condition: '', jump_to: '' } },
  end:      { label: '结束节点',   kind: 'control', default: {} },

  content_generate:     { label: 'LLM 内容生成', kind: 'executor', color: 'primary', default: { topic: '', brand: 'HiveMTK', keyword: '', advantages: '', platform: '' } },
  content_score:        { label: '内容质量评分', kind: 'executor', color: 'warning', default: { min_score: 70, brand: 'HiveMTK' } },
  eeat_enhance:         { label: 'EEAT 权威增强', kind: 'executor', color: 'success', default: { brand: 'HiveMTK' } },
  fact_density_enhance: { label: '事实密度增强', kind: 'executor', color: 'success', default: { target_density: 0.8 } },
  verify:               { label: '品牌提及验证', kind: 'executor', color: 'info', default: { brand: 'HiveMTK', queries: [] } },
  query_probe:          { label: '搜索引擎探针', kind: 'executor', color: 'primary', default: { keyword: '', engine: 'qwen' } },
  source_attribution:   { label: '来源归因分析', kind: 'executor', color: 'info', default: {} },
  content_gap_fill:     { label: '内容缺口补全', kind: 'executor', color: 'warning', default: { keyword: '' } },
  capture_lead:         { label: '线索自动捕获', kind: 'executor', color: 'danger', default: {} },
}

const workflows = ref([])
const workflowLoading = ref(false)
const currentWorkflow = ref(null)
const wfName = ref('')
const steps = ref([])
const running = ref(false)
const saving = ref(false)
const deleting = ref(false)
const busy = computed(() => running.value || saving.value || deleting.value)
const lastExecution = ref(null)

const executions = ref([])
const execLoading = ref(false)

const stepMeta = (type, key) => {
  const meta = STEP_TYPES[type]
  if (!meta) return key === 'label' ? (type || '未知') : undefined
  return meta[key]
};

const selectWorkflow = (w) => {
  if (busy.value) return
  lastExecution.value = null
  currentWorkflow.value = w
  wfName.value = w.name || ''
  steps.value = Array.isArray(w.steps) ? JSON.parse(JSON.stringify(w.steps)) : []
  for (const step of steps.value) {
    if (step.type === 'content_score' && !(step.min_score > 0)) {
      step.min_score = STEP_TYPES.content_score.default.min_score
    }
  }
  loadExecutions()
}

const onNewWorkflow = () => {
  selectWorkflow({ name: '新工作流', steps: [] })
}

const addStep = (type) => {
  if (busy.value || !currentWorkflow.value || !STEP_TYPES[type]) return
  steps.value.push({ type, ...JSON.parse(JSON.stringify(STEP_TYPES[type].default)) })
}

const removeStep = (idx) => steps.value.splice(idx, 1)
const moveStep = (idx, dir) => {
  const target = idx + dir
  if (target < 0 || target >= steps.value.length) return
  const [item] = steps.value.splice(idx, 1)
  steps.value.splice(target, 0, item)
}

const persistWorkflow = async () => {
  const { id, enabled, schedule, conditions } = currentWorkflow.value
  const name = wfName.value.trim()
  if (!name) {
    ElMessage.warning('请填写工作流名称')
    return
  }
  try {
    const payload = { name, steps: JSON.parse(JSON.stringify(steps.value)), enabled, schedule, conditions }
    const result = id
      ? await updateWorkflow(id, payload)
      : await saveWorkflow(payload)
    if (typeof result?.id !== 'string' || !result.id.trim() || (id && result.id !== id)) {
      ElMessage.error('保存结果未返回匹配的工作流 ID')
      return
    }
    currentWorkflow.value = { ...currentWorkflow.value, ...result }
    wfName.value = result.name || name
    return result.id
  } catch (e) {
    if (!isUserReportedError(e)) ElMessage.error('保存失败：' + (e?.message || e))
  }
}

const onSaveWorkflow = async () => {
  if (busy.value || !currentWorkflow.value) return
  saving.value = true
  try {
    if (!await persistWorkflow()) return
    ElMessage.success('保存成功')
    await Promise.all([loadWorkflows(), loadExecutions()])
  } finally {
    saving.value = false
  }
}

const onDeleteWorkflow = async () => {
  if (busy.value || !currentWorkflow.value?.id) return
  deleting.value = true
  try {
    await ElMessageBox.confirm(
      `确认删除工作流「${currentWorkflow.value.name || currentWorkflow.value.id}」？删除后不可恢复。`,
      '删除确认',
      { type: 'warning', confirmButtonText: '确认删除', cancelButtonText: '取消' }
    )
  } catch {
    deleting.value = false
    return
  }
  try {
    await deleteWorkflow(currentWorkflow.value.id)
    ElMessage.success('已删除')
    clearWorkflow()
  } catch (e) {
    if (!isUserReportedError(e)) ElMessage.error(e?.message || '删除失败')
  } finally {
    deleting.value = false
  }
}

const clearWorkflow = () => {
  currentWorkflow.value = null
  steps.value = []
  lastExecution.value = null
  loadExecutions()
  loadWorkflows()
}

const onRunNow = async () => {
  if (busy.value || !currentWorkflow.value) return
  running.value = true
  lastExecution.value = null
  try {
    const id = await persistWorkflow()
    if (!id) return
    loadWorkflows()
    const execution = await runWorkflow(id)
    if (execution?.workflow_id !== id || !execution.id) {
      ElMessage.warning('执行结果未确认，请查看执行记录')
      return
    }
    lastExecution.value = execution
    if (execution.status === 'success') ElMessage.success('工作流执行成功')
    else if (execution.status === 'failed') ElMessage.error(`工作流执行失败：${execution.error || '请查看步骤结果'}`)
    else ElMessage.warning(`工作流状态：${execStatusLabel(execution.status)}`)
  } catch (e) {
    const status = e?.response?.status
    if (status === 404) {
      ElMessage.warning('工作流不存在或已被删除，已刷新列表')
      clearWorkflow()
    } else if (!isUserReportedError(e)) {
      ElMessage.error('执行失败：' + (e?.message || e))
    }
  } finally {
    running.value = false
    loadExecutions()
  }
}

// 执行状态枚举（success/failed/running）直接显示英文，中文界面里像调试残留。
const execStatusLabel = (s) => ({
  success: '成功', done: '完成', failed: '失败', error: '失败',
  running: '运行中', pending: '排队中', stopped: '已停止'
}[s] || s || '-')

const execStatusType = (s) => {
  if (s === 'running' || s === 'pending') return 'warning'
  if (s === 'success' || s === 'done') return 'success'
  if (s === 'failed' || s === 'error') return 'danger'
  return 'info'
}

let workflowRequest = 0
const loadWorkflows = async () => {
  const request = ++workflowRequest
  workflowLoading.value = true
  try {
    const data = await listWorkflows()
    if (request !== workflowRequest) return
    workflows.value = Array.isArray(data) ? data : (data?.list || data?.items || [])
    if (!currentWorkflow.value && workflows.value.length) selectWorkflow(workflows.value[0])
  } catch (e) {
    if (request === workflowRequest && !isUserReportedError(e)) ElMessage.error('工作流列表加载失败')
  } finally {
    if (request === workflowRequest) workflowLoading.value = false
  }
}
let executionRequest = 0
const loadExecutions = async () => {
  const request = ++executionRequest
  const id = currentWorkflow.value?.id
  executions.value = []
  if (!id) { execLoading.value = false; return }
  execLoading.value = true
  try {
    const data = await listWorkflowExecutions(id)
    if (request !== executionRequest) return
    executions.value = Array.isArray(data) ? data : (data?.list || data?.items || [])
  } catch (e) {
    if (request === executionRequest && !isUserReportedError(e)) ElMessage.error('执行记录加载失败')
  } finally {
    if (request === executionRequest) execLoading.value = false
  }
}

onMounted(() => { loadWorkflows() })
</script>

<style lang="scss" scoped>
.workflow-item {
  display: flex;
  flex-direction: column;
  width: 100%;
  text-align: left;
  font: inherit;
  color: inherit;
  border: 1px solid transparent;
  padding: $spacing-md;
  border-radius: 6px;
  cursor: pointer;
  background: var(--el-fill-color-light);
  transition: background .15s;
}
.workflow-item:disabled { cursor: wait; }
.workflow-item:enabled:hover { background: var(--el-fill-color); }
.workflow-item.active { background: var(--el-color-primary-light-9); border: 1px solid var(--el-color-primary-light-5); }
.step-block {
  display: flex;
  align-items: flex-start;
  gap: $spacing-md;
  padding: $spacing-md 16px;
  border-radius: 8px;
  margin-bottom: $spacing-md;
  background: var(--el-fill-color-light);
  border: 1px solid var(--el-border-color-lighter);
}
.step-index {
  width: 28px;
  height: 28px;
  border-radius: 50%;
  background: var(--el-color-primary);
  color: $bg-color;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: $font-size-base;
  flex-shrink: 0;
}
.step-body { flex: 1; min-width: 0; }
.step-title { font-weight: 600; margin-bottom: $spacing-sm; }
.step-config .el-input, .step-config .el-select { width: 100%; }
.step-actions { display: flex; flex-direction: column; gap: $spacing-xs; }
.step-keywords { border-left: 3px solid $warning-color; }
.step-generate { border-left: 3px solid $primary-color; }
.step-optimize { border-left: 3px solid $success-color; }
.step-verify { border-left: 3px solid $primary-color; }
.step-publish { border-left: 3px solid $danger-color; }

/* 控制节点 */
.step-trigger  { border-left: 3px solid #909399; background: var(--el-fill-color-light); }
.step-action   { border-left: 3px solid #606266; background: var(--el-fill-color-light); }
.step-decision { border-left: 3px solid #e6a23c; background: var(--el-color-warning-light-9); }
.step-end      { border-left: 3px solid #67c23a; background: var(--el-color-success-light-9); }

/* 执行器节点 */
.step-content_generate     { border-left: 3px solid var(--el-color-primary); }
.step-content_score        { border-left: 3px solid var(--el-color-warning); }
.step-eeat_enhance         { border-left: 3px solid var(--el-color-success); }
.step-fact_density_enhance { border-left: 3px solid var(--el-color-success); }
.step-verify               { border-left: 3px solid var(--el-color-info); }
.step-query_probe          { border-left: 3px solid var(--el-color-primary); }
.step-source_attribution   { border-left: 3px solid var(--el-color-info); }
.step-content_gap_fill     { border-left: 3px solid var(--el-color-warning); }
.step-capture_lead         { border-left: 3px solid var(--el-color-danger); }
</style>
