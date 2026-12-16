<template>
  <div
    class="notify-identity-select"
    :data-testid="testId"
  >
    <el-select
      :model-value="currentValue"
      filterable
      clearable
      allow-create
      default-first-option
      :loading="loading"
      :placeholder="placeholder"
      style="width: 100%"
      @update:model-value="onUpdate"
    >
      <el-option
        v-for="option in selectOptions"
        :key="option.value"
        :label="option.label"
        :value="option.value"
      />
    </el-select>
    <div
      v-if="showHint"
      class="notify-identity-select-hint"
    >
      {{ hintText }}
    </div>
  </div>
</template>

<script setup>
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

const props = defineProps({
  modelValue: { type: String, default: '' },
  options: { type: Array, default: () => [] },
  loading: { type: Boolean, default: false },
  reason: { type: String, default: '' },
  placeholder: { type: String, default: '' },
  testId: { type: String, default: '' }
})
const emit = defineEmits(['update:modelValue'])
const { t } = useI18n()

const currentValue = computed(() => String(props.modelValue || '').trim())

const normalizedOptions = computed(() => {
  const seen = new Set()
  const result = []
  for (const option of props.options || []) {
    const value = String(option?.value ?? '').trim()
    if (!value || seen.has(value)) continue
    seen.add(value)
    result.push({
      value,
      label: String(option?.label || value)
    })
  }
  return result
})

const selectOptions = computed(() => {
  const options = [...normalizedOptions.value]
  if (currentValue.value && !options.some((option) => option.value === currentValue.value)) {
    options.unshift({
      value: currentValue.value,
      label: t('employeeNotify.currentIdentity', { value: currentValue.value })
    })
  }
  return options
})

const showHint = computed(() => !props.loading && !normalizedOptions.value.length)
const hintText = computed(() => props.reason || t('employeeNotify.identityEmptyHint'))

const onUpdate = (value) => {
  emit('update:modelValue', String(value ?? '').trim())
}
</script>

<style scoped>
.notify-identity-select {
  width: 100%;
}
.notify-identity-select-hint {
  margin-top: 4px;
  font-size: 12px;
  line-height: 1.4;
  color: #909399;
}
</style>
