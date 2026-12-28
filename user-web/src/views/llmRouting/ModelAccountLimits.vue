<template>
  <details class="account-limits">
    <summary>{{ t('modelJourney.limits') }}</summary>
    <div class="limit-fields">
      <el-form-item
        v-for="field in fields"
        :key="field.name"
        :label="field.label"
        label-width="auto"
      >
        <el-input-number
          :model-value="account[field.name]"
          :min="0"
          :step="1"
          controls-position="right"
          :aria-label="field.label"
          @update:model-value="emit('update', field.name, $event)"
        />
      </el-form-item>
    </div>
  </details>
</template>

<script setup>
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

defineProps({ account: { type: Object, required: true } })
const emit = defineEmits(['update'])
const { t } = useI18n()
const fields = computed(() => [
  { name: 'qps', label: 'QPS' },
  { name: 'burst', label: 'Burst' },
  { name: 'max_concurrency', label: t('modelJourney.concurrency') },
  { name: 'weight', label: t('modelJourney.weight') }
])
</script>

<style scoped>
.account-limits { margin-top: 10px; }
summary { cursor: pointer; color: var(--el-color-primary); }
.limit-fields { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 200px), 1fr)); gap: 10px; margin-top: 8px; }
.el-input-number { width: 100%; }
</style>
