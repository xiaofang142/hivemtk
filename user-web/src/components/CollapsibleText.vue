<template>
  <div
    class="collapsible-text"
    data-testid="collapsible-text"
  >
    <div
      class="collapsible-text-body"
      :class="{ 'is-collapsed': collapsible && !expanded }"
    >
      <slot>{{ text }}</slot>
    </div>
    <el-button
      v-if="collapsible"
      link
      type="primary"
      size="small"
      data-testid="collapsible-text-toggle"
      @click="expanded = !expanded"
    >
      {{ expanded ? t('supplyChain.workspace.common.collapse') : t('supplyChain.workspace.common.expand') }}
    </el-button>
  </div>
</template>

<script setup>
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { normalizedDisplayText } from '@/utils/supplyChainDisplay'

const props = defineProps({
  text: { type: String, default: '' },
  maxLength: { type: Number, default: 120 }
})
const { t } = useI18n({ useScope: 'global' })
const expanded = ref(false)
const collapsible = computed(() => Array.from(normalizedDisplayText(props.text)).length > props.maxLength)
</script>

<style scoped>
.collapsible-text-body {
  overflow-wrap: anywhere;
  white-space: pre-wrap;
}
.collapsible-text-body.is-collapsed {
  display: -webkit-box;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 2;
  overflow: hidden;
}
</style>
