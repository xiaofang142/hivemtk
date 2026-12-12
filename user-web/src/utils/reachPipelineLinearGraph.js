export const reachPipelineStepKinds = [
  ['audience', 'reachPipeline.stepAudience'],
  ['content_prepare', 'reachPipeline.stepContentPrepare'],
  ['account_select', 'reachPipeline.stepAccountSelect'],
  ['rate_limit', 'reachPipeline.stepRateLimit'],
  ['message_gen', 'reachPipeline.stepMessageGen'],
  ['send', 'reachPipeline.stepSend'],
  ['track_result', 'reachPipeline.stepTrackResult'],
  ['retry', 'reachPipeline.stepRetry'],
  ['report', 'reachPipeline.stepReport']
]

export const clonePipelineValue = (value) => JSON.parse(JSON.stringify(value))

export function pipelineStepsToGraph(steps, translate) {
  const storedSteps = Array.isArray(steps) ? steps : [steps]
  const labels = new Map(reachPipelineStepKinds)
  const nodes = storedSteps.map((step, index) => ({
    id: `step_${index + 1}`,
    type: 'default',
    position: { x: 60 + index * 230, y: 100 },
    sourcePosition: 'right',
    targetPosition: 'left',
    data: {
      type: step,
      label: labels.has(step) ? translate(labels.get(step)) : JSON.stringify(step) ?? String(step)
    }
  }))
  const edges = nodes.slice(1).map((node, index) => ({
    id: `edge_${index + 1}`,
    source: nodes[index].id,
    target: node.id
  }))
  return { nodes, edges }
}

export function validateLinearPipelineGraph({ nodes = [], edges = [] }) {
  const reject = (errorKey) => ({ valid: false, errorKey, orderedNodes: [] })
  if (!nodes.length) return reject('pipelineEditor.emptyGraph')
  const byId = new Map(nodes.map((node) => [node.id, node]))
  if (byId.size !== nodes.length || nodes.some((node) => !node.id)) return reject('pipelineEditor.invalidGraph')
  const successors = new Map(nodes.map((node) => [node.id, []]))
  const incoming = new Map(nodes.map((node) => [node.id, 0]))
  for (const edge of edges) {
    if (!byId.has(edge.source) || !byId.has(edge.target)) return reject('pipelineEditor.invalidGraph')
    successors.get(edge.source).push(edge.target)
    incoming.set(edge.target, incoming.get(edge.target) + 1)
  }
  if (nodes.some((node) => successors.get(node.id).length > 1 || incoming.get(node.id) > 1)) {
    return reject('pipelineEditor.branchGraph')
  }
  const remaining = new Map(incoming)
  const queue = nodes.filter((node) => !incoming.get(node.id)).map((node) => node.id)
  const orderedNodes = []
  for (let index = 0; index < queue.length; index++) {
    const id = queue[index]
    orderedNodes.push(byId.get(id))
    for (const target of successors.get(id)) {
      remaining.set(target, remaining.get(target) - 1)
      if (!remaining.get(target)) queue.push(target)
    }
  }
  if (orderedNodes.length !== nodes.length) return reject('pipelineEditor.cyclicGraph')
  if (edges.length !== nodes.length - 1) return reject('pipelineEditor.disconnectedGraph')
  return { valid: true, orderedNodes }
}

export function validateReachPipelineGraph(graph) {
  const result = validateLinearPipelineGraph(graph)
  if (!result.valid) return result
  const supported = new Set(reachPipelineStepKinds.map(([kind]) => kind))
  const unknown = result.orderedNodes.find((node) => !supported.has(node.data?.type))
  if (unknown) {
    return {
      valid: false,
      errorKey: 'pipelineEditor.unknownStep',
      errorParams: { step: JSON.stringify(unknown.data?.type) ?? String(unknown.data?.type) },
      orderedNodes: []
    }
  }
  if (!result.orderedNodes.some((node) => node.data.type === 'send')) {
    return { valid: false, errorKey: 'reachPipeline.stepMustIncludeSend', orderedNodes: [] }
  }
  return result
}
