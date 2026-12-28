import { computed, onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { LlmRoutingApi } from '@/api/llmRouting'

function readModelOptions(response) {
  const list = [response, response?.data, response?.list, response?.items].find(Array.isArray)
  if (!list) return null
  const byModel = new Map()
  for (const item of list) {
    const model = typeof item?.model === 'string' ? item.model.trim() : ''
    if (!model || item.enabled !== true) continue
    if (byModel.has(model)) {
      byModel.set(model, { value: model, label: model })
      continue
    }
    byModel.set(model, {
      value: model,
      label: item.display_name ? `${model}（${item.display_name}）` : model,
      source: item.source,
      cost: item.cost_per_1k,
      inputCost: item.cost_per_1k_input,
      outputCost: item.cost_per_1k_output,
      separatePricing: item.separate_pricing
    })
  }
  return Array.from(byModel.values())
}

const validCost = cost => Number.isFinite(cost) && cost >= 0

function describePrice(option, t) {
  if (option?.separatePricing !== false && validCost(option?.inputCost) && validCost(option?.outputCost)) {
    return t('agentJourney.splitPrice', { input: option.inputCost, output: option.outputCost })
  }
  if (!option?.separatePricing && validCost(option?.cost)) return t('agentJourney.price', { cost: option.cost })
  return t('agentJourney.priceUnknown')
}

export function useAgentModelCatalog(form, allowInitialSelection) {
  const { t } = useI18n()
  const modelState = ref('loading')
  const options = ref([])
  const selectedOption = computed(() => options.value.find(item => item.value === form.llm_model))
  const modelSummary = computed(() => {
    if (!form.llm_model) return t('agentJourney.default')
    const option = selectedOption.value
    const source = ['platform', 'self'].includes(option?.source) ? option.source : 'sourceUnknown'
    return t('agentJourney.selected', { model: form.llm_model, source: t(`agentJourney.${source}`), price: describePrice(option, t) })
  })
  const selectableModels = computed(() => {
    const model = String(form.llm_model || '').trim()
    if (!model || selectedOption.value) return options.value
    return [...options.value, { value: model, label: t('agentJourney.historical', { model }), disabled: true }]
  })

  let requestNumber = 0
  onBeforeUnmount(() => { requestNumber++ })
  async function loadModelOptions() {
    const request = ++requestNumber
    modelState.value = 'loading'
    options.value = []
    try {
      const response = await LlmRoutingApi.getModelList({ purpose: 'agent' })
      if (request !== requestNumber) return
      const loaded = readModelOptions(response)
      if (!loaded) {
        modelState.value = 'failed'
        return
      }
      options.value = loaded
      modelState.value = loaded.length ? 'ready' : 'empty'
      if (loaded.length && !form.llm_model && allowInitialSelection()) form.llm_model = loaded[0].value
    } catch (error) {
      if (request !== requestNumber) return
      const status = error?.status ?? error?.response?.status
      modelState.value = Number(status) === 403 || Number(error?.bizCode) === 403 ? 'denied' : 'failed'
    }
  }
  return { loadModelOptions, modelState, selectableModels, selectedOption, modelSummary }
}
