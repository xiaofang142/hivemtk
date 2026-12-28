<template>
  <div class="model-key-field">
    <div class="key-actions">
      <el-tag
        :type="configured ? 'success' : 'info'"
        size="small"
      >
        {{ t(configured ? 'modelJourney.configured' : 'modelJourney.notConfigured') }}
      </el-tag>
      <el-button
        v-if="configured"
        type="primary"
        link
        @click="toggleReplacement"
      >
        {{ t(replacing ? 'modelJourney.cancelReplace' : 'modelJourney.replace') }}
      </el-button>
    </div>
    <el-input
      v-if="!configured || replacing"
      v-model="keyDraft"
      type="password"
      autocomplete="new-password"
      :aria-label="t('modelJourney.keyInput')"
      :placeholder="t('modelJourney.keyInput')"
    />
    <el-text
      v-if="issue"
      type="warning"
      role="alert"
    >
      {{ issue }}
    </el-text>
    <el-text
      v-else-if="configured && replacing && !keyDraft.trim()"
      type="info"
      size="small"
    >
      {{ t('modelJourney.keepKey') }}
    </el-text>
  </div>
</template>

<script setup>
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'

const props = defineProps({
  configured: Boolean,
  issue: { type: String, default: '' },
  resetKey: { type: Number, default: 0 }
})
const keyDraft = defineModel({ type: String, required: true })
const { t } = useI18n()
const replacing = ref(Boolean(keyDraft.value))

watch(() => props.resetKey, () => {
  keyDraft.value = ''
  replacing.value = false
})

function toggleReplacement() {
  replacing.value = !replacing.value
  if (!replacing.value) keyDraft.value = ''
}
</script>

<style scoped>
.model-key-field { width: 100%; display: grid; gap: 4px; }
.key-actions { display: flex; align-items: center; gap: 12px; min-height: 32px; }
</style>
