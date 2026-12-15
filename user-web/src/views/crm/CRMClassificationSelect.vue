<template>
  <el-select
    :model-value="modelValue"
    filterable
    clearable
    :allow-create="searchableHistory"
    :aria-label="t(field)"
    :placeholder="t(field)"
    @update:model-value="value => emit('update:modelValue', value || '')"
  >
    <el-option
      v-for="item in options"
      :key="item.code"
      :value="item.code"
      :label="item.enabled ? item.name : `${item.name} (${t('retired')})`"
      :disabled="!searchableHistory && !item.enabled"
    />
    <el-option
      v-if="modelValue && !options.some(item => item.code === modelValue)"
      :label="`${modelValue} (${t('history')})`"
      :value="modelValue"
      disabled
    />
  </el-select>
</template>

<script setup>
import { useResourceText } from './resourceFields'

defineProps({
  modelValue: { type: String, default: '' }, field: { type: String, required: true },
  options: { type: Array, required: true }, searchableHistory: Boolean,
})
const emit = defineEmits(['update:modelValue'])
const t = useResourceText()
</script>
