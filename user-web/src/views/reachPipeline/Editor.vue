<template>
  <div class="reach-pipeline-editor-page">
    <el-form
      :model="pipelineForm"
      label-position="top"
      class="pipeline-metadata"
      :disabled="loading || saving"
    >
      <el-form-item :label="$t('reachPipeline.name')">
        <el-input
          v-model="pipelineForm.name"
          name="pipeline-name"
          :placeholder="$t('reachPipeline.namePlaceholder')"
        />
      </el-form-item>
      <el-form-item :label="$t('reachPipeline.channel')">
        <ChannelSelect
          v-model="pipelineForm.channel"
          :placeholder="$t('reachPipeline.channelPlaceholder')"
        />
      </el-form-item>
      <el-form-item :label="$t('reachPipeline.description')">
        <el-input
          v-model="pipelineForm.description"
          name="pipeline-description"
          :placeholder="$t('reachPipeline.optional')"
        />
      </el-form-item>
    </el-form>
    <p
      v-if="loading"
      role="status"
    >
      {{ translateEditor('pipelineEditor.loading') }}
    </p>
    <p
      v-if="editorError"
      role="alert"
      class="pipeline-error"
    >
      {{ editorError }}
    </p>
    <VueFlowCanvas
      :title="pipelineId ? `${pipelineForm.name} (#${pipelineId})` : $t('reachPipeline.newPipeline')"
      :initial-nodes="initialNodes"
      :initial-edges="initialEdges"
      :node-templates="nodeTemplates"
      :disabled="loading || loadFailed || saving"
      :saving="saving"
      :validate="validateReachPipelineGraph"
      @save="onSave"
      @validate="onValidate"
    />
    <details
      v-if="original"
      class="pipeline-settings"
    >
      <summary>{{ translateEditor('pipelineEditor.configuration') }}</summary>
      <h3>{{ $t('reachPipeline.retryPolicy') }}</h3>
      <pre>{{ original.retry_policy }}</pre>
      <h3>{{ $t('reachPipeline.rateLimitConfig') }}</h3>
      <pre>{{ original.rate_limit }}</pre>
    </details>
  </div>
</template>

<script setup>
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import VueFlowCanvas from '@/components/VueFlowCanvas.vue'
import ChannelSelect from '@/components/ChannelSelect.vue'
import { reachPipelineApi } from '@/api/reachPipeline'
import { isUserReportedError } from '@/utils/errorReporting'
import { clonePipelineValue, pipelineStepsToGraph, reachPipelineStepKinds, validateReachPipelineGraph } from '@/utils/reachPipelineLinearGraph'
import { reachPipelineEditorMessages } from '@/utils/reachPipelineEditorMessages'

const route = useRoute()
const router = useRouter()
const { t: translateEditor } = useI18n({ useScope: 'local', messages: reachPipelineEditorMessages })
const { t: globalTranslate } = useI18n({ useScope: 'global' })
const pipelineId = computed(() => route.params.id)
const initialNodes = ref([])
const initialEdges = ref([])
const original = ref(null)
const pipelineForm = reactive({ name: '', description: '', channel: '' })
const loading = ref(false)
const loadFailed = ref(false)
const saving = ref(false)
const editorError = ref('')
const nodeTemplates = computed(() => reachPipelineStepKinds.map(([type, key]) => ({ type, label: globalTranslate(key) })))
const supportedChannels = new Set(['wecom', 'sms', 'email', 'card', 'dingtalk', 'douyin', 'kuaishou', 'xiaohongshu', 'telegram', 'whatsapp', 'feishu'])
let loadSequence = 0
let createdId = null

function hydratePipeline(pipeline) {
  original.value = clonePipelineValue(pipeline)
  pipelineForm.name = pipeline.name ?? ''
  pipelineForm.description = pipeline.description ?? ''
  pipelineForm.channel = pipeline.channel ?? ''
  const graph = pipelineStepsToGraph(pipeline.steps, globalTranslate)
  initialNodes.value = graph.nodes
  initialEdges.value = graph.edges
  const validation = validateReachPipelineGraph(graph)
  editorError.value = validation.valid ? '' : translateValidationError(validation)
}

function translateValidationError(validation) {
  const translate = validation.errorKey.startsWith('pipelineEditor.') ? translateEditor : globalTranslate
  return translate(validation.errorKey, validation.errorParams ?? {})
}

async function load(id) {
  const sequence = ++loadSequence
  if (String(id ?? '') === String(createdId ?? '') && createdId) return
  createdId = null
  original.value = null
  initialNodes.value = []
  initialEdges.value = []
  Object.assign(pipelineForm, { name: '', description: '', channel: '' })
  editorError.value = ''
  loadFailed.value = false
  loading.value = Boolean(id)
  if (!id) return
  try {
    const pipeline = await reachPipelineApi.getPipeline(id)
    if (sequence !== loadSequence) return
    if (!pipeline || !Array.isArray(pipeline.steps)) throw new Error('Invalid pipeline response')
    hydratePipeline(pipeline)
  } catch (error) {
    if (sequence !== loadSequence) return
    loadFailed.value = true
    editorError.value = translateEditor('pipelineEditor.loadFailed')
    if (!isUserReportedError(error)) ElMessage.error(editorError.value)
  } finally {
    if (sequence === loadSequence) loading.value = false
  }
}

async function onSave(graph) {
  if (saving.value || loading.value || loadFailed.value) return
  const validation = validateReachPipelineGraph(graph)
  if (!validation.valid) {
    editorError.value = translateValidationError(validation)
    ElMessage.warning(editorError.value)
    return
  }
  if (!pipelineForm.name.trim()) {
    editorError.value = globalTranslate('reachPipeline.nameRequired')
    ElMessage.warning(globalTranslate('reachPipeline.nameRequired'))
    return
  }
  if (!supportedChannels.has(pipelineForm.channel)) {
    editorError.value = pipelineForm.channel ? translateEditor('pipelineEditor.invalidChannel') : globalTranslate('reachPipeline.channelPlaceholder')
    ElMessage.warning(editorError.value)
    return
  }
  const payload = {
    name: pipelineForm.name,
    description: pipelineForm.description,
    channel: pipelineForm.channel,
    steps: validation.orderedNodes.map((node) => node.data.type)
  }
  if (original.value) {
    payload.retry_policy = clonePipelineValue(original.value.retry_policy ?? {})
    payload.rate_limit = clonePipelineValue(original.value.rate_limit ?? {})
  }
  saving.value = true
  editorError.value = ''
  const sequence = loadSequence
  try {
    const id = pipelineId.value || createdId
    const saved = id
      ? await reachPipelineApi.updatePipeline(id, payload)
      : await reachPipelineApi.createPipeline(payload)
    if (sequence !== loadSequence) return
    if (!saved?.id || !Array.isArray(saved.steps)) throw new Error('Invalid pipeline response')
    hydratePipeline(saved)
    if (!id) {
      createdId = saved.id
      await router.replace(`/reachPipeline/editor/${saved.id}`)
    }
    ElMessage.success(globalTranslate('已保存'))
  } catch (error) {
    if (sequence !== loadSequence) return
    editorError.value = translateEditor('pipelineEditor.saveFailed')
    if (!isUserReportedError(error)) ElMessage.error(editorError.value)
  } finally {
    saving.value = false
  }
}

function onValidate(validation) {
  editorError.value = ''
  if (validation.valid) ElMessage.success(translateEditor('pipelineEditor.validGraph'))
}

watch(pipelineId, load, { immediate: true })
</script>

<style scoped>
.reach-pipeline-editor-page { padding: 20px; }
.pipeline-metadata { display: grid; grid-template-columns: 1fr 200px 2fr; gap: 16px; }
.pipeline-error { color: #b42318; }
.pipeline-settings { margin-top: 20px; font-size: 13px; }
.pipeline-settings pre { white-space: pre-wrap; overflow-wrap: anywhere; }
@media (max-width: 700px) { .pipeline-metadata { grid-template-columns: 1fr; gap: 0; } }
</style>
