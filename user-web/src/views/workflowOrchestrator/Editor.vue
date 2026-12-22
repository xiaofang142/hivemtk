<template>
  <div class="workflow-editor-page">
    <el-page-header
      :content="`工作流编辑 - ${workflowId}`"
      @back="goBack"
    />

    <el-card class="editor-card">
      <template #header>
        <div class="card-header">
          <span>{{ $t('流程定义') }}</span>
          <div class="header-actions">
            <el-select
              :model-value="currentVersion?.id"
              :disabled="saving"
              style="width: 140px"
              :placeholder="$t('选择版本')"
              @change="onVersionChange"
            >
              <el-option
                v-for="v in versions"
                :key="v.id"
                :label="`${v.version}v - ${statusText(v.status)}`"
                :value="v.id"
              />
            </el-select>
            <el-button
              v-if="currentVersion && currentVersion.status === 'draft'"
              type="success"
              :disabled="saving"
              @click="publishCurrent"
            >
              {{ $t('发布此版本') }}
            </el-button>
            <el-button
              type="primary"
              :disabled="saving || currentVersion?.status !== 'draft'"
              @click="save"
            >
              {{ $t('保存') }}
            </el-button>
            <el-button
              :disabled="saving || !currentVersion"
              @click="saveAsNew"
            >
              {{ $t('保存为新版本') }}
            </el-button>
          </div>
        </div>
      </template>

      <div
        v-if="currentVersion"
        class="editor-body"
        :inert="saving"
      >
        <div class="palette">
          <h4>{{ $t('节点类型') }}</h4>
          <div
            v-for="type in nodeTypes"
            :key="type.value"
            class="palette-item"
            role="button"
            tabindex="0"
            :class="{ active: selectedNodeType === type.value }"
            @click="selectedNodeType = type.value"
            @keydown.enter.prevent="selectedNodeType = type.value"
            @keydown.space.prevent="selectedNodeType = type.value"
          >
            <el-icon><component :is="type.icon" /></el-icon>
            <span>{{ type.label }}</span>
          </div>

          <el-divider />
          <h4>{{ $t('添加节点') }}</h4>
          <el-button
            type="primary"
            @click="addNode"
          >
            {{ $t('添加到画布') }}
          </el-button>

          <el-divider />

          <h4>{{ $t('画布操作') }}</h4>
          <el-button
            :disabled="nodes.length === 0"
            @click="autoLayout"
          >
            {{ $t('自动布局') }}
          </el-button>
          <el-button
            type="danger"
            plain
            @click="clearAll"
          >
            {{ $t('清空画布') }}
          </el-button>

          <el-divider />
          <div class="palette-tip">
            <p>{{ $t('从节点右侧圆点拖到目标节点创建连线。选中连线后可编辑标签或删除连线。') }}</p>
          </div>
        </div>

        
        <div class="canvas">
          <div class="canvas-header">
            <span>{{ $t('画布') }} · 节点 {{ nodes.length }} · 连线 {{ edges.length }}</span>
          </div>
          <div
            ref="canvasBodyRef"
            class="canvas-body"
            @pointermove="onPointerMove"
            @pointerup="onPointerUp"
            @pointercancel="cancelPointer"
            @lostpointercapture="cancelPointer"
          >
            <svg class="edge-svg">
              <defs>
                <marker
                  id="wf-arrow"
                  viewBox="0 0 10 10"
                  refX="9"
                  refY="5"
                  markerWidth="8"
                  markerHeight="8"
                  orient="auto-start-reverse"
                >
                  <path
                    d="M 0 0 L 10 5 L 0 10 z"
                    fill="#909399"
                  />
                </marker>
              </defs>
              <path
                v-for="(edge, idx) in edgePaths"
                :key="'ep-' + idx"
                :d="edge.path"
                class="edge-path"
                marker-end="url(#wf-arrow)"
                role="button"
                tabindex="0"
                :aria-label="`${$t('连线标签')} ${edges[idx].source} → ${edges[idx].target} ${edge.label}`"
                :aria-pressed="selectedEdge === edges[idx]"
                @click="selectEdge(idx)"
                @keydown.enter.prevent="selectEdge(idx)"
                @keydown.space.prevent="selectEdge(idx)"
              />
              <text
                v-for="(edge, idx) in edgePaths"
                :key="'el-' + idx"
                :x="edge.labelX"
                :y="edge.labelY"
                class="edge-label"
              >{{ edge.label || '' }}</text>
              
              <path
                v-if="linking.active"
                :d="tempEdgePath"
                class="edge-path temp-edge"
              />
            </svg>

            <div
              v-for="(node, idx) in nodes"
              :key="node.id"
              class="node-box"
              :data-node-index="idx"
              role="button"
              tabindex="0"
              :style="{ left: node.x + 'px', top: node.y + 'px' }"
              :class="[`node-${node.type}`, { selected: idx === selectedNodeIdx, 'link-target': linking.active && linking.sourceIdx !== idx && !isLinkedFromSource(idx) }]"
              @click="selectNode(idx)"
              @keydown.enter.self.prevent="selectNode(idx)"
              @keydown.space.self.prevent="selectNode(idx)"
              @pointerdown.stop="onPointerDown(idx, $event)"
            >
              <div class="node-type-tag">
                {{ nodeTypeLabel(node.type) }}
              </div>
              <div class="node-label">
                {{ node.label || `节点 ${idx + 1}` }}
              </div>
              <el-button
                class="node-delete"
                type="danger"
                size="small"
                circle
                @pointerdown.stop
                @click.stop="removeNode(idx)"
              >
                <el-icon><Delete /></el-icon>
              </el-button>
              
              <span
                class="node-handle handle-out"
                :title="$t('拖拽创建连线')"
                @pointerdown.stop.prevent="onLinkStart(idx, $event)"
              />
            </div>

            <el-empty
              v-if="nodes.length === 0"
              :description="$t('从左侧选择节点类型，点击添加到画布')"
            />
          </div>
        </div>

        
        <div class="properties">
          <h4>{{ selectedEdge ? $t('连线标签') : $t('节点属性') }}</h4>
          <template v-if="selectedEdge">
            <p>{{ selectedEdge.source }} → {{ selectedEdge.target }}</p>
            <el-input
              v-model.trim="selectedEdge.label"
              :aria-label="$t('连线标签')"
            />
            <el-button
              type="danger"
              plain
              @click="removeSelectedEdge"
            >
              {{ $t('删除连线') }}
            </el-button>
          </template>
          <template v-else-if="selectedNodeIdx >= 0 && nodes[selectedNodeIdx]">
            <el-form
              :model="nodes[selectedNodeIdx]"
              label-width="90px"
              size="small"
            >
              <el-form-item :label="$t('标签')">
                <el-input v-model="nodes[selectedNodeIdx].label" />
              </el-form-item>
              <el-form-item :label="$t('节点 ID')">
                <el-input
                  v-model="nodes[selectedNodeIdx].id"
                  disabled
                />
              </el-form-item>
              <el-form-item :label="$t('类型')">
                <el-tag>{{ nodeTypeLabel(nodes[selectedNodeIdx].type) }}</el-tag>
              </el-form-item>
              <el-form-item :label="$t('X 坐标')">
                <el-input-number
                  v-model="nodes[selectedNodeIdx].x"
                  :min="0"
                  :max="800"
                />
              </el-form-item>
              <el-form-item :label="$t('Y 坐标')">
                <el-input-number
                  v-model="nodes[selectedNodeIdx].y"
                  :min="0"
                  :max="500"
                />
              </el-form-item>
              <el-form-item :label="$t('配置')">
                <el-input
                  v-model="nodes[selectedNodeIdx].config_text"
                  type="textarea"
                  :rows="4"
                  placeholder="{&quot;action&quot;: &quot;send_email&quot;}"
                />
              </el-form-item>
            </el-form>
          </template>
          <el-empty
            v-else
            :description="$t('请选择一个节点')"
          />

          <el-divider />
          <h4>{{ $t('JSON 预览') }}</h4>
          <el-input
            type="textarea"
            :model-value="definitionJson"
            :rows="8"
            readonly
            placeholder="保存后显示 JSON"
          />
        </div>
      </div>
    </el-card>
  </div>
</template>

<script setup>
import { ref, reactive, computed, onMounted, onBeforeUnmount } from 'vue'
import { onBeforeRouteLeave, onBeforeRouteUpdate, useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Delete, Lightning, Operation, Share, ForkSpoon, VideoPlay } from '@element-plus/icons-vue'
import { workflowOrchestratorApi } from '@/api/workflowOrchestrator.js'
import { buildPayloadDefinition } from '../../utils/workflowDefinition.js'
import { isConfirmCancel, actionErrorMessage } from '../../utils/workflowAction.js'

const route = useRoute()
const router = useRouter()
const workflowId = computed(() => route.params.workflow_id || '')

const goBack = () => {
  const back = window.history.state?.back
  if (typeof back === 'string' && back.startsWith('/workflow-orchestrator')) {
    router.back()
  } else {
    router.push({ name: 'WorkflowOrchestratorList' })
  }
}

const nodeTypes = [
  { value: 'trigger', label: '触发器', icon: Lightning },
  { value: 'action', label: '动作', icon: Operation },
  { value: 'condition', label: '条件', icon: ForkSpoon },
  { value: 'subflow', label: '子流程', icon: Share },
  { value: 'egolite_run', label: 'EGO 执行', icon: VideoPlay }
]

const nodeTypeLabel = (v) => nodeTypes.find(t => t.value === v)?.label || v
const selectedNodeType = ref('trigger')
const selectedNodeIdx = ref(-1)
const selectedEdge = ref(null)

const selectNode = (idx) => {
  selectedEdge.value = null
  selectedNodeIdx.value = idx
}

const selectEdge = (idx) => {
  selectedNodeIdx.value = -1
  selectedEdge.value = definition.edges[idx]
}

const versions = ref([])
const currentVersion = ref(null)
const saving = ref(false)
const definition = reactive({ nodes: [], edges: [] })

const NODE_W = 140;
const NODE_H = 56

const canvasBodyRef = ref(null)

const dragging = reactive({
  active: false,
  idx: -1,
  offsetX: 0,
  offsetY: 0,
  pointerId: -1
});

const linking = reactive({
  active: false,
  sourceIdx: -1,
  sourceId: '',
  pointerId: -1,
  curX: 0,
  curY: 0
});

const nodes = computed({
  get: () => definition.nodes,
  set: (v) => { definition.nodes = v }
})
const edges = computed({
  get: () => definition.edges,
  set: (v) => { definition.edges = v }
})

const definitionJson = computed(() => JSON.stringify(definition, null, 2))
const savedCanvas = ref(definitionJson.value)
const hasChanges = computed(() => savedCanvas.value !== definitionJson.value)

const confirmDiscard = async () => {
  if (saving.value) return false
  if (!hasChanges.value) return true
  try {
    await ElMessageBox.confirm('画布有未保存的修改，确认放弃？', '放弃修改', { type: 'warning' })
    return true
  } catch {
    return false
  }
}

const warnBeforeUnload = (event) => {
  if (!hasChanges.value && !saving.value) return
  event.preventDefault()
  event.returnValue = true
}

onBeforeRouteLeave(confirmDiscard)
onBeforeRouteUpdate(confirmDiscard)

const edgePaths = computed(() => {
  return definition.edges.map((edge) => {
    const sNode = definition.nodes.find((n) => n.id === edge.source)
    const tNode = definition.nodes.find((n) => n.id === edge.target)
    if (!sNode || !tNode) {
      return { path: '', labelX: 0, labelY: 0, label: edge.label || '' }
    }
    const sx = (sNode.x || 0) + NODE_W
    const sy = (sNode.y || 0) + NODE_H / 2
    const tx = (tNode.x || 0)
    const ty = (tNode.y || 0) + NODE_H / 2
    const dx = Math.max(Math.abs(tx - sx) / 2, 30)
    const c1x = sx + dx
    const c2x = tx - dx
    const path = `M ${sx} ${sy} C ${c1x} ${sy}, ${c2x} ${ty}, ${tx} ${ty}`
    const labelX = (sx + tx) / 2
    const labelY = (sy + ty) / 2 - 4
    return { path, labelX, labelY, label: edge.label || '' }
  })
});

const onPointerDown = (idx, ev) => {
  const node = definition.nodes[idx]
  if (!node || dragging.active || linking.active) return
  dragging.active = true
  dragging.idx = idx
  dragging.pointerId = ev.pointerId
  const canvasRect = canvasBodyRef.value?.getBoundingClientRect()
  const canvasLeft = canvasRect ? canvasRect.left : 0
  const canvasTop = canvasRect ? canvasRect.top : 0
  dragging.offsetX = ev.clientX - canvasLeft - (node.x || 0);
  dragging.offsetY = ev.clientY - canvasTop - (node.y || 0)
  try { ev.target.setPointerCapture?.(ev.pointerId) } catch { cancelPointer(ev) }
};

const onPointerMove = (ev) => {
  if (dragging.active && dragging.pointerId === ev.pointerId && dragging.idx >= 0) {
    const node = definition.nodes[dragging.idx]
    if (!node) { dragging.active = false; dragging.idx = -1; return }
    const canvasRect = canvasBodyRef.value?.getBoundingClientRect()
    if (!canvasRect) return
    const localX = ev.clientX - canvasRect.left
    const localY = ev.clientY - canvasRect.top
    const x = Math.max(0, Math.min(localX - dragging.offsetX, canvasRect.width - NODE_W))
    const y = Math.max(0, Math.min(localY - dragging.offsetY, canvasRect.height - NODE_H))
    node.x = Math.round(x)
    node.y = Math.round(y)
    return
  }
  if (linking.active && linking.pointerId === ev.pointerId) {
    const canvasRect = canvasBodyRef.value?.getBoundingClientRect()
    if (!canvasRect) return
    linking.curX = ev.clientX - canvasRect.left
    linking.curY = ev.clientY - canvasRect.top
  }
}

const releasePointer = (target, pointerId) => {
  try { target?.releasePointerCapture?.(pointerId) } catch { return }
}

const cancelPointer = (ev) => {
  if (dragging.active && dragging.pointerId === ev.pointerId) {
    dragging.active = false
    dragging.idx = -1
    releasePointer(ev.target, dragging.pointerId)
  }
  if (linking.active && linking.pointerId === ev.pointerId) {
    linking.active = false
    linking.sourceIdx = -1
    linking.sourceId = ''
    releasePointer(ev.target, linking.pointerId)
    linking.pointerId = -1
  }
}

const onPointerUp = (ev) => {
  try {
    if (!linking.active || linking.pointerId !== ev.pointerId) return
    const target = document.elementFromPoint(ev.clientX, ev.clientY)?.closest('.node-box')
    if (!target || !canvasBodyRef.value?.contains(target)) return
    const targetIdx = Number(target.dataset.nodeIndex)
    const targetId = definition.nodes[targetIdx]?.id
    if (!targetId || !linking.sourceId || linking.sourceId === targetId) return
    if (isLinkedFromSource(targetIdx)) {
      ElMessage.warning('已存在相同连线')
      return
    }
    definition.edges.push({ source: linking.sourceId, target: targetId, label: '' })
    ElMessage.success('已添加连线')
  } finally {
    cancelPointer(ev)
  }
}

onBeforeUnmount(() => {
  window.removeEventListener('beforeunload', warnBeforeUnload)
  dragging.active = false
  linking.active = false
})

const onLinkStart = (idx, ev) => {
  const node = definition.nodes[idx]
  if (!node || dragging.active || linking.active) return
  linking.active = true
  linking.sourceIdx = idx
  linking.sourceId = node.id
  linking.pointerId = ev.pointerId
  const canvasRect = canvasBodyRef.value?.getBoundingClientRect()
  linking.curX = ev.clientX - (canvasRect?.left || 0)
  linking.curY = ev.clientY - (canvasRect?.top || 0)
  try { ev.target.setPointerCapture?.(ev.pointerId) } catch { cancelPointer(ev) }
};

const isLinkedFromSource = (idx) => {
  if (!linking.active) return false
  const targetId = definition.nodes[idx]?.id
  const sourceId = linking.sourceId
  return definition.edges.some(e =>
    (e.source || e.from) === sourceId && (e.target || e.to) === targetId
  )
}

const tempEdgePath = computed(() => {
  if (!linking.active) return ''
  const sNode = definition.nodes[linking.sourceIdx]
  if (!sNode) return ''
  const sx = (sNode.x || 0) + NODE_W
  const sy = (sNode.y || 0) + NODE_H / 2
  const tx = linking.curX
  const ty = linking.curY
  const dx = Math.max(Math.abs(tx - sx) / 2, 30)
  const c1x = sx + dx
  const c2x = tx - dx
  return `M ${sx} ${sy} C ${c1x} ${sy}, ${c2x} ${ty}, ${tx} ${ty}`
});

let idCounter = 1;
const addNode = () => {
  const type = selectedNodeType.value
  const newNode = {
    id: `node_${Date.now()}_${idCounter++}`,
    type,
    label: nodeTypeLabel(type),
    x: 100 + nodes.value.length * 40,
    y: 100 + nodes.value.length * 30,
    config_text: ''
  }
  definition.nodes.push(newNode)
  selectNode(definition.nodes.length - 1)
}

const removeNode = (idx) => {
  const removedId = definition.nodes[idx]?.id
  definition.nodes.splice(idx, 1)
  if (removedId) {
    definition.edges = definition.edges.filter(e => (e.source || e.from) !== removedId && (e.target || e.to) !== removedId)
  }
  if (!definition.edges.includes(selectedEdge.value)) selectedEdge.value = null
  if (selectedNodeIdx.value === idx) selectedNodeIdx.value = -1
  else if (selectedNodeIdx.value > idx) selectedNodeIdx.value--
}

const removeSelectedEdge = () => {
  const index = definition.edges.indexOf(selectedEdge.value)
  if (index >= 0) definition.edges.splice(index, 1)
  selectedEdge.value = null
}

const clearAll = async () => {
  try {
    await ElMessageBox.confirm('确认清空所有节点？', '确认', { type: 'warning' })
    definition.nodes = []
    definition.edges = []
    selectNode(-1)
  } catch { return }
}

const autoLayout = () => {
  const nodeCount = definition.nodes.length
  if (nodeCount === 0) return
  const inDegree = {};
  const adj = {}
  definition.nodes.forEach(n => { inDegree[n.id] = 0; adj[n.id] = [] })
  definition.edges.forEach(e => {
    const s = e.source || e.from
    const t = e.target || e.to
    if (s && t && inDegree[t] !== undefined) {
      inDegree[t] += 1
      if (adj[s]) adj[s].push(t)
    }
  })
  const layers = {};
  let frontier = definition.nodes.filter(n => inDegree[n.id] === 0).map(n => n.id)
  frontier.forEach(id => { layers[id] = 0 })
  let iter = 0;
  while (frontier.length > 0 && iter < nodeCount * 2) {
    const next = []
    frontier.forEach(s => {
      (adj[s] || []).forEach(t => {
        const candidate = (layers[s] || 0) + 1
        if (layers[t] === undefined || layers[t] < candidate) {
          layers[t] = candidate
        }
        next.push(t)
      })
    })
    frontier = [...new Set(next)]
    iter++
  }
  definition.nodes.forEach(n => {
    if (layers[n.id] === undefined) layers[n.id] = 0
  });
  const byLayer = {};
  definition.nodes.forEach(n => {
    const d = layers[n.id]
    if (!byLayer[d]) byLayer[d] = []
    byLayer[d].push(n)
  })
  const COL_W = 200
  const ROW_H = 90
  const START_X = 40
  const START_Y = 40
  Object.keys(byLayer).sort((a, b) => a - b).forEach((d) => {
    const group = byLayer[d]
    group.forEach((n, i) => {
      n.x = START_X + Number(d) * COL_W
      n.y = START_Y + i * ROW_H
    })
  })
};

const loadVersions = async () => {
  try {
    const result = await workflowOrchestratorApi.listVersions(workflowId.value)
    const records = result?.data ?? result
    versions.value = Array.isArray(records) ? records : (Array.isArray(records?.list) ? records.list : [])
    const requestedId = route.query.version_id
    if (requestedId !== undefined) {
      currentVersion.value = versions.value.find(version => String(version.id) === requestedId)
    } else {
      currentVersion.value = versions.value.find(version => version.definition?.nodes?.length) || versions.value[0]
    }
    if (!currentVersion.value) {
      ElMessage.error('工作流版本不存在，请重新选择')
      return
    }
    loadDefinition()
    savedCanvas.value = definitionJson.value
  } catch (e) {
    ElMessage.error('加载版本失败: ' + (e?.message || ''))
  }
};

const loadDefinition = () => {
  if (!currentVersion.value) return
  selectNode(-1)
  const def = currentVersion.value.definition || {}
  const rawNodes = Array.isArray(def.nodes) ? def.nodes : []
  const rawEdges = Array.isArray(def.edges) ? def.edges : []
  definition.nodes = rawNodes.map((n) => {
    const cfg = n.config || {}
    let configText
    try {
      configText = Object.keys(cfg).length ? JSON.stringify(cfg) : (n.config_text || '')
    } catch {
      configText = n.config_text || ''
    }
    return {
      ...n,
      x: typeof n.x === 'number' ? n.x : 100,
      y: typeof n.y === 'number' ? n.y : 100,
      config_text: configText
    }
  });
  definition.edges = rawEdges.map((e) => ({
    source: e.source || e.from || '',
    target: e.target || e.to || '',
    label: e.label || ''
  }))
}

const onVersionChange = (id) => {
  return router.replace({ query: { ...route.query, version_id: String(id) } })
}

const statusText = (s) => ({ draft: '草稿', published: '已发布', archived: '已归档' }[s] || s)

const validateDefinition = () => {
  const ids = new Set(definition.nodes.map(n => n.id))
  if (ids.size !== definition.nodes.length) {
    return '存在重复的节点 ID'
  }
  const seen = new Set();
  for (const e of definition.edges) {
    const s = e.source || e.from
    const t = e.target || e.to
    if (!s || !t) return '连线缺少 source/target'
    if (!ids.has(s) || !ids.has(t)) return `连线引用了不存在的节点：${s} -> ${t}`
    if (s === t) return `节点不能连接到自身：${s}`
    const key = `${s}|${t}|${e.label || ''}`
    if (seen.has(key)) return `存在重复连线：${s} -> ${t}`
    seen.add(key)
  }
  return ''
};

const serializeCanvas = () => {
  const err = validateDefinition()
  if (err) throw new Error(err)
  return buildPayloadDefinition(definition)
}

const checkDraft = async (version, expectedRevision) => {
  const result = await workflowOrchestratorApi.getVersion(version.id, { _silent: true })
  const latest = result?.data ?? result
  if (latest?.id !== version.id || latest.status !== 'draft' || latest.revision !== expectedRevision) {
    throw new Error('草稿已变更，请另存当前修改或重新加载版本')
  }
}

const saveDraft = async (publish) => {
  const version = currentVersion.value
  if (saving.value || version?.status !== 'draft') return
  saving.value = true
  const canvas = definitionJson.value
  const expectedRevision = version.revision
  let publishing = false
  try {
    if (!Number.isSafeInteger(expectedRevision) || expectedRevision < 0) throw new Error('草稿修订号无效，请重新加载版本')
    const payloadDefinition = serializeCanvas()
    if (publish) {
      const action = hasChanges.value ? '保存修改并发布' : '发布'
      try {
        await ElMessageBox.confirm(`确认${action}版本 ${version.version}v？`, '发布确认', { type: 'warning' })
      } catch (e) {
        if (isConfirmCancel(e)) return
        throw e
      }
    }
    await checkDraft(version, expectedRevision)
    if (canvas !== definitionJson.value) throw new Error('画布已变更，请重新确认')
    if (!publish || hasChanges.value) {
      await workflowOrchestratorApi.updateVersion(version.id, {
        name: version.name,
        description: version.description,
        changelog: version.changelog,
        definition: payloadDefinition,
        expected_revision: expectedRevision
      }, { _silent: true })
      version.revision = expectedRevision + 1
      if (publish) await checkDraft(version, version.revision)
      savedCanvas.value = canvas
    }
    if (!publish) {
      ElMessage.success('保存成功')
      return
    }
    if (hasChanges.value) throw new Error('画布已变更，请重新确认')
    publishing = true
    await workflowOrchestratorApi.publishVersion(version.id, { expected_revision: version.revision }, { _silent: true })
    version.status = 'published'
    version.revision++
    ElMessage.success('发布成功')
  } catch (e) {
    if ((e?.status ?? e?.response?.status) === 409 || e?.bizCode === 'WORKFLOW_STATE_CONFLICT_8301') savedCanvas.value = null
    ElMessage.error(actionErrorMessage(publish ? '发布' : '保存', e))
    if (publishing) {
      try {
        const result = await workflowOrchestratorApi.getVersion(version.id, { _silent: true })
        const latest = result?.data ?? result
        version.status = latest.status
        if (version.revision !== latest.revision) savedCanvas.value = null
      } catch (readError) {
        ElMessage.error(actionErrorMessage('核对发布状态', readError))
      }
    }
  } finally {
    saving.value = false
  }
}

const save = () => saveDraft(false)
const publishCurrent = () => saveDraft(true)

const saveAsNew = async () => {
  if (saving.value || !currentVersion.value) return
  saving.value = true
  const canvas = definitionJson.value
  let created
  try {
    const payloadDefinition = serializeCanvas()
    if (!payloadDefinition.nodes.length) throw new Error('画布为空，无法另存为新版本；请先添加节点')
    const result = await workflowOrchestratorApi.createVersion({
      workflow_id: workflowId.value,
      name: `${workflowId.value}_v${versions.value.length + 1}`,
      description: currentVersion.value?.description || '',
      definition: payloadDefinition
    })
    created = result?.data ?? result
    if (!created?.id) throw new Error('未返回新版本 ID，请刷新列表核对')
    savedCanvas.value = canvas
    ElMessage.success('新版本创建成功')
  } catch (e) {
    ElMessage.error('创建失败: ' + (e?.message || ''))
    return
  } finally {
    saving.value = false
  }
  await onVersionChange(created.id)
}

onMounted(() => {
  window.addEventListener('beforeunload', warnBeforeUnload)
  loadVersions()
})
</script>

<style scoped>
.workflow-editor-page {
  padding: 16px;
}
.editor-card {
  margin-top: 16px;
}
.card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
.header-actions {
  display: flex;
  gap: 8px;
}
.editor-body {
  display: grid;
  grid-template-columns: 200px 1fr 280px;
  gap: 16px;
  min-height: 500px;
}
.palette {
  border-right: 1px solid var(--el-border-color-light);
  padding-right: 16px;
}
.palette h4, .properties h4 {
  margin: 8px 0;
  font-size: 13px;
  color: var(--el-text-color-secondary);
}
.palette-item {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 12px;
  border-radius: 4px;
  cursor: pointer;
  margin-bottom: 6px;
  background: var(--el-fill-color-light);
  transition: background 0.2s;
}
.palette-item:hover {
  background: var(--el-fill-color);
}
.palette-item.active {
  background: var(--el-color-primary-light-9);
  color: var(--el-color-primary);
}
.canvas {
  border: 1px dashed var(--el-border-color);
  border-radius: 8px;
  overflow: hidden;
  position: relative;
}
.canvas-header {
  background: var(--el-fill-color-light);
  padding: 6px 12px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
  border-bottom: 1px solid var(--el-border-color-light);
}
.canvas-body {
  position: relative;
  min-height: 400px;
  padding: 20px;
}
.edge-svg {
  position: absolute;
  top: 0;
  left: 0;
  width: 100%;
  height: 100%;
  pointer-events: none;
  z-index: 0;
}
.edge-path {
  fill: none;
  stroke: #909399;
  stroke-width: 2;
  pointer-events: stroke;
  cursor: pointer;
}
.edge-path:hover, .edge-path:focus-visible, .edge-path[aria-pressed="true"] {
  stroke: var(--el-color-primary);
  stroke-width: 4;
}
.edge-label {
  font-size: 11px;
  fill: #606266;
  pointer-events: none;
}
.node-box {
  touch-action: none;
  position: absolute;
  width: 140px;
  padding: 10px 12px;
  border-radius: 8px;
  border: 2px solid var(--el-border-color);
  background: white;
  cursor: move;
  transition: border-color 0.2s;
  z-index: 1;
}
.node-box.selected {
  border-color: var(--el-color-primary);
  box-shadow: 0 2px 8px rgba(64, 158, 255, 0.2);
}
.node-box.node-trigger {
  border-color: #E6A23C;
  background: #fdf6ec;
}
.node-box.node-action {
  border-color: #409EFF;
  background: #ecf5ff;
}
.node-box.node-condition {
  border-color: #67C23A;
  background: #f0f9eb;
}
.node-box.node-subflow {
  border-color: #909399;
  background: #f4f4f5;
}
.node-type-tag {
  font-size: 11px;
  color: var(--el-text-color-secondary);
  margin-bottom: 4px;
}
.node-label {
  font-size: 13px;
  font-weight: 500;
  word-break: break-all;
}
.node-delete {
  position: absolute;
  top: -10px;
  right: -10px;
  display: none;
}
.node-box:hover .node-delete {
  display: block;
}
.edge-line {
  position: absolute;
  top: 50%;
  transform: translateY(-50%);
  display: flex;
  align-items: center;
  gap: 4px;
  z-index: 0;
}
.properties {
  border-left: 1px solid var(--el-border-color-light);
  padding-left: 16px;
}
.palette-tip {
  margin-top: 12px;
  font-size: 11px;
  color: var(--el-text-color-secondary);
}
.palette-tip p { margin: 4px 0; }
.node-handle {
  position: absolute;
  width: 12px;
  height: 12px;
  border-radius: 50%;
  background: var(--el-color-primary);
  border: 2px solid white;
  box-shadow: 0 1px 3px rgba(0,0,0,0.15);
  cursor: crosshair;
  transition: transform 0.1s, background 0.1s;
  z-index: 2;
}
.handle-out {
  right: -6px;
  top: 50%;
  transform: translateY(-50%);
}
.node-handle:hover {
  transform: translateY(-50%) scale(1.3);
  background: #f56c6c;
}
.node-box.link-target {
  border-color: var(--el-color-primary);
  box-shadow: 0 0 0 2px var(--el-color-primary-light-9);
}
.edge-path.temp-edge {
  pointer-events: none;
  stroke: var(--el-color-primary);
  stroke-dasharray: 6 4;
  stroke-width: 2;
  animation: dash 0.6s linear infinite;
}
@keyframes dash {
  to { stroke-dashoffset: -10; }
}
</style>
