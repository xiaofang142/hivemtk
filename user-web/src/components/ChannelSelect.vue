<template>
  <el-select
    :model-value="modelValue"
    :placeholder="placeholder"
    :clearable="clearable"
    :filterable="filterable"
    :disabled="disabled"
    :size="size"
    @update:model-value="onChange"
  >
    <el-option
      v-for="opt in options"
      :key="opt.value"
      :label="opt.label"
      :value="opt.value"
    />
  </el-select>
</template>

<script setup>
import { computed, onMounted, watch } from 'vue'
import { useChannelGroupStore } from '@/stores/channelGroup'

const props = defineProps({
  modelValue: { type: [String, Number], default: null },
  placeholder: { type: String, default: '请选择渠道分组' },
  clearable: { type: Boolean, default: true },
  filterable: { type: Boolean, default: false },
  disabled: { type: Boolean, default: false },
  size: { type: String, default: 'default' },
  valueKey: { type: String, default: 'group_code' },
  includeDisabled: { type: Boolean, default: false },
  options: { type: Array, default: null }
})
const emit = defineEmits(['update:modelValue', 'change'])

const groups = useChannelGroupStore()
onMounted(() => {
  if (props.includeDisabled) groups.ensureAll()
  else groups.ensure()
})

watch(() => props.includeDisabled, (includeDisabled) => {
  if (includeDisabled) groups.ensureAll()
})

const options = computed(() => {
  if (props.options) {
    return props.options.map((opt) => (typeof opt === 'string' ? { value: opt, label: opt } : opt))
  }
  const source = props.includeDisabled && groups.allGroups.length ? groups.allGroups : groups.groups
  return source.map((group) => ({
    value: props.valueKey === 'id' ? group.id : group.group_code,
    label: group.name || group.group_code,
    code: group.group_code,
    id: group.id
  }))
})

function onChange(value) {
  emit('update:modelValue', value)
  emit('change', value)
}
</script>
