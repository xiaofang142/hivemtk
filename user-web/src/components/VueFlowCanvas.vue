<template>
  <div class="vue-flow-page">
    <div class="flow-header">
      <h2>{{ title }}</h2>
      <div class="flow-actions">
        <el-button
          :disabled="disabled"
          @click="validateGraph"
        >
          {{ $t('校验') }}
        </el-button>
        <el-button
          type="primary"
          :disabled="disabled"
          :loading="saving"
          @click="onSave"
        >
          {{ $t('保存') }}
        </el-button>
      </div>
    </div>
    <p class="flow-instructions">
      {{ translateEditor('pipelineEditor.linearHint') }}
    </p>
    <p
      v-if="validationError"
      class="flow-error"
      role="alert"
    >
      {{ validationError }}
    </p>
    <div class="flow-workspace">
      <VueFlow
        ref="flowCanvas"
        v-model:nodes="nodes"
        v-model:edges="edges"
        :default-viewport="{ x: 0, y: 0, zoom: 1 }"
        :min-zoom="0.2"
        :max-zoom="4"
        :nodes-draggable="!disabled"
        :nodes-connectable="!disabled"
        :delete-key-code="disabled ? null : ['Backspace', 'Delete']"
        class="flow-canvas"
        @dragover="onDragOver"
        @drop="onDrop"
        @connect="onConnect"
        @node-click="onNodeClick"
      >
        <Background
          pattern-color="#E2E8F0"
          :gap="16"
        />
        <Controls />
        <MiniMap />
      </VueFlow>
      <aside class="flow-node-panel">
        <h3>{{ $t('节点库') }}</h3>
        <button
          v-for="template in nodeTemplates"
          :key="template.type"
          type="button"
          class="node-template"
          :disabled="disabled"
          :draggable="!disabled"
          @dragstart="onDragStart($event, template)"
          @click="addNodeFromPalette(template)"
          @keydown.enter.prevent="addNodeFromPalette(template)"
          @keydown.space.prevent="addNodeFromPalette(template)"
        >
          {{ template.label }}
        </button>
        <div
          v-if="selectedNode"
          class="flow-step-editor"
        >
          <el-select
            :model-value="selectedNode.data.type"
            :aria-label="translateEditor('pipelineEditor.stepKind')"
            :disabled="disabled"
            @update:model-value="changeSelectedStep"
          >
            <el-option
              v-for="template in nodeTemplates"
              :key="template.type"
              :value="template.type"
              :label="template.label"
            />
          </el-select>
          <el-button
            type="danger"
            plain
            :disabled="disabled"
            @click="removeSelectedStep"
          >
            {{ translateEditor('pipelineEditor.removeStep') }}
          </el-button>
        </div>
        <p v-else>
          {{ translateEditor('pipelineEditor.selectStep') }}
        </p>
      </aside>
    </div>
  </div>
</template>

<script setup>
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { VueFlow, Position } from '@vue-flow/core'
import { Background } from '@vue-flow/background'
import { Controls } from '@vue-flow/controls'
import { MiniMap } from '@vue-flow/minimap'
import { clonePipelineValue, validateLinearPipelineGraph } from '@/utils/reachPipelineLinearGraph'
import { reachPipelineEditorMessages } from '@/utils/reachPipelineEditorMessages'
import '@vue-flow/core/dist/style.css'
import '@vue-flow/core/dist/theme-default.css'
import '@vue-flow/controls/dist/style.css'
import '@vue-flow/minimap/dist/style.css'

const props = defineProps({
  title: { type: String, default: '' },
  initialNodes: { type: Array, default: () => [] },
  initialEdges: { type: Array, default: () => [] },
  nodeTemplates: { type: Array, default: () => [] },
  disabled: { type: Boolean, default: false },
  saving: { type: Boolean, default: false },
  validate: { type: Function, default: validateLinearPipelineGraph }
})
const emit = defineEmits(['save', 'validate'])
const { t: translateEditor } = useI18n({ useScope: 'local', messages: reachPipelineEditorMessages })
const { t: globalTranslate } = useI18n({ useScope: 'global' })
const nodes = ref([])
const edges = ref([])
const flowCanvas = ref(null)
const selectedNodeId = ref(null)
const selectedNode = computed(() => nodes.value.find((node) => node.id === selectedNodeId.value))
const validationError = ref('')
let nextNodeId = 1
let nextEdgeId = 1

watch(() => [props.initialNodes, props.initialEdges], ([initialNodes, initialEdges]) => {
  nodes.value = clonePipelineValue(initialNodes)
  edges.value = clonePipelineValue(initialEdges)
  selectedNodeId.value = null
  validationError.value = ''
}, { immediate: true, deep: true })

function onDragStart(event, template) {
  if (props.disabled || !event.dataTransfer) return
  event.dataTransfer.setData('application/vueflow', JSON.stringify({ type: template.type }))
  event.dataTransfer.effectAllowed = 'move'
}

function onDragOver(event) {
  if (props.disabled) return
  event.preventDefault()
  if (event.dataTransfer) event.dataTransfer.dropEffect = 'move'
}

function onDrop(event) {
  if (props.disabled) return
  event.preventDefault()
  try {
    const dropped = JSON.parse(event.dataTransfer?.getData('application/vueflow') || 'null')
    const template = props.nodeTemplates.find((candidate) => candidate.type === dropped?.type)
    if (!template || !flowCanvas.value?.screenToFlowCoordinate) return
    appendNode(template, flowCanvas.value.screenToFlowCoordinate({ x: event.clientX, y: event.clientY }))
  } catch {
    validationError.value = translateEditor('pipelineEditor.invalidGraph')
  }
}

function addNodeFromPalette(template) {
  if (props.disabled) return
  const index = nodes.value.length
  appendNode(template, { x: 60 + (index % 4) * 230, y: 100 + Math.floor(index / 4) * 140 })
}

function appendNode(template, position) {
  let id
  do { id = `node_${nextNodeId++}` } while (nodes.value.some((node) => node.id === id))
  nodes.value = [...nodes.value, {
    id, type: 'default', position,
    data: { ...clonePipelineValue(template.defaultData ?? {}), label: template.label, type: template.type },
    sourcePosition: Position.Right, targetPosition: Position.Left
  }]
  selectedNodeId.value = id
  validationError.value = ''
}

function onConnect(connection) {
  if (props.disabled) return
  const { source, target } = connection
  if (!nodes.value.some((node) => node.id === source) || !nodes.value.some((node) => node.id === target)) return
  if (edges.value.some((edge) => edge.source === source && edge.target === target)) return
  let id
  do { id = `connection_${nextEdgeId++}` } while (edges.value.some((edge) => edge.id === id))
  edges.value = [...edges.value, { ...connection, id }]
  validationError.value = ''
}

function onNodeClick({ node }) {
  selectedNodeId.value = node.id
}

function changeSelectedStep(type) {
  if (props.disabled) return
  const template = props.nodeTemplates.find((candidate) => candidate.type === type)
  if (!template) return
  nodes.value = nodes.value.map((node) => node.id === selectedNodeId.value
    ? { ...node, data: { ...node.data, type, label: template.label } }
    : node)
  validationError.value = ''
}

function removeSelectedStep() {
  if (props.disabled) return
  const id = selectedNodeId.value
  nodes.value = nodes.value.filter((node) => node.id !== id)
  edges.value = edges.value.filter((edge) => edge.source !== id && edge.target !== id)
  selectedNodeId.value = null
  validationError.value = ''
}

function validateGraph() {
  const result = props.validate({ nodes: nodes.value, edges: edges.value })
  const translate = result.errorKey?.startsWith('pipelineEditor.') ? translateEditor : globalTranslate
  validationError.value = result.valid ? '' : translate(result.errorKey, result.errorParams ?? {})
  emit('validate', { ...result, nodes: nodes.value, edges: edges.value })
  return result
}

function onSave() {
  if (props.disabled || props.saving || !validateGraph().valid) return
  emit('save', clonePipelineValue({ nodes: nodes.value, edges: edges.value }))
}
</script>

<style scoped>
.vue-flow-page { display: flex; flex-direction: column; height: max(560px, calc(100vh - 300px)); gap: 12px; }
.flow-header { display: flex; justify-content: space-between; align-items: center; gap: 12px; padding: 12px 16px; background: #fff; border-radius: 8px; }
.flow-header h2 { margin: 0; font-size: 18px; }
.flow-instructions, .flow-error { margin: 0; font-size: 13px; }
.flow-instructions { color: #475569; }
.flow-error { color: #b42318; }
.flow-workspace { display: flex; flex: 1; min-height: 0; gap: 16px; }
.flow-canvas { flex: 1; min-width: 0; height: 100%; background: #f8fafc; border-radius: 8px; }
.flow-node-panel { width: 220px; box-sizing: border-box; background: #fff; border-radius: 8px; padding: 16px; overflow-y: auto; }
.flow-node-panel h3 { margin: 0 0 12px; font-size: 14px; color: #475569; }
.flow-node-panel p { font-size: 13px; color: #475569; }
.node-template { display: block; width: 100%; text-align: start; border: 1px solid #cbd5e1; padding: 10px 12px; margin-bottom: 8px; background: #f1f5f9; border-radius: 6px; cursor: grab; font-size: 13px; color: #1e293b; }
.node-template:hover { background: #e2e8f0; }
.node-template:focus-visible { outline: 2px solid #2563eb; outline-offset: 2px; }
.node-template:disabled { cursor: default; opacity: .6; }
.flow-step-editor { display: grid; gap: 12px; margin-top: 16px; }
@media (max-width: 700px) {
  .flow-workspace { flex-direction: column; }
  .flow-node-panel { width: 100%; max-height: 180px; }
}
</style>
