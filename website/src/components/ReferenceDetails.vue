<script setup>
import { useI18n } from 'vue-i18n'

defineProps({ blocks: { type: Array, required: true } })
const { t } = useI18n()
const translate = (text) => /[\u3400-\u9fff]/u.test(text) ? t(text) : text
</script>

<template>
  <div v-for="block in blocks" :key="block.title" class="reference-block">
    <h3>{{ $t(block.title) }}</h3>
    <p v-for="paragraph in block.paragraphs" :key="paragraph">{{ $t(paragraph) }}</p>
    <div v-if="block.rows" class="reference-table" role="region" :aria-label="$t(block.title)" tabindex="0">
      <table>
        <caption>{{ $t(block.title) }}</caption>
        <thead><tr><th v-for="column in block.columns" :key="column" scope="col">{{ $t(column) }}</th></tr></thead>
        <tbody>
          <tr v-for="row in block.rows" :key="row[0]">
            <td v-for="(cell, columnIndex) in row" :key="columnIndex">
              <code v-if="block.codeColumns?.includes(columnIndex)">{{ cell }}</code>
              <template v-else>{{ translate(cell) }}</template>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <pre v-if="block.code" tabindex="0" :aria-label="$t(block.title)"><code>{{ block.code }}</code></pre>
  </div>
</template>

<style scoped>
.reference-block { margin-block: 28px; min-width: 0; }
h3 { font-size: 1.08rem; margin: 28px 0 12px; color: var(--text); }
p { color: var(--text-secondary); line-height: 1.8; margin-block: 0 12px; font-size: 0.95rem; }
.reference-table { overflow-x: auto; margin-block: 12px 18px; border: 1px solid var(--border); border-radius: var(--radius-sm); }
table { width: 100%; border-collapse: collapse; font-size: 0.88rem; }
caption { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
th, td { padding: 12px 14px; text-align: start; border-bottom: 1px solid var(--border); vertical-align: top; min-width: 120px; }
th { background: var(--bg-card); color: var(--text); font-weight: 600; }
td { color: var(--text-secondary); line-height: 1.75; }
tr:last-child td { border-bottom: 0; }
code { font-family: var(--font-mono); font-size: 0.84em; overflow-wrap: anywhere; }
pre { direction: ltr; text-align: left; background: #0d1117; color: #c9d1d9; padding: 18px; border: 1px solid var(--border); border-radius: var(--radius-sm); overflow-x: auto; line-height: 1.7; }
.reference-table:focus-visible, pre:focus-visible { outline: 2px solid var(--primary); outline-offset: 3px; }
</style>
