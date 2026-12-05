<template>
  <el-dialog
    :model-value="modelValue"
    :title="t('inboxT10.summary.title')"
    width="min(820px, calc(100vw - 24px))"
    top="5vh"
    append-to-body
    destroy-on-close
    @update:model-value="emit('update:modelValue', $event)"
  >
    <div
      v-if="loading"
      class="summary-state"
      role="status"
    >
      <el-icon><Loading /></el-icon>
      <p>{{ t('inboxT10.summary.loading') }}</p>
    </div>
    <div
      v-else-if="!poster"
      class="summary-state"
    >
      <p role="status">
        {{ statusMessage }}
      </p>
      <el-button
        v-if="canRetry"
        :icon="RefreshRight"
        @click="generateSummary"
      >
        {{ t('inboxT10.summary.retry') }}
      </el-button>
    </div>
    <div
      v-else
      class="summary-scroll"
    >
      <article
        ref="posterElement"
        class="summary-poster"
      >
        <header class="poster-header">
          <div class="poster-copy">
            <p class="poster-kicker">
              {{ poster.is_group ? t('inboxT10.summary.group') : t('inboxT10.summary.direct') }}
            </p>
            <h2>{{ poster.title || t('inboxT10.summary.title') }}</h2>
            <p
              v-if="poster.model"
              class="poster-model"
            >
              {{ poster.model }}
            </p>
            <p
              v-if="dateRange"
              class="poster-meta"
            >
              {{ t('inboxT10.summary.range', { range: dateRange }) }}
            </p>
            <p class="poster-meta">
              {{ coverage }}
            </p>
            <p
              v-if="isExtractive"
              class="poster-fallback"
              role="status"
            >
              {{ fallbackNotice }}
            </p>
          </div>
          <div
            class="poster-art"
            aria-hidden="true"
          >
            <el-icon class="poster-art-back">
              <ChatDotRound />
            </el-icon>
            <el-icon class="poster-art-front">
              <ChatLineRound />
            </el-icon>
          </div>
        </header>

        <div class="poster-grid">
          <div
            v-for="(column, columnIndex) in columns"
            :key="columnIndex"
            class="poster-column"
          >
            <section
              v-for="section in column"
              :key="section.number"
              class="poster-card"
              :class="`poster-card--${section.tone}`"
            >
              <h3><span aria-hidden="true">{{ section.number }}</span>{{ section.title }}</h3>
              <p v-if="section.text">
                {{ section.text }}
              </p>
              <ul
                v-else-if="section.items?.length"
                class="poster-list"
              >
                <li
                  v-for="(item, index) in section.items"
                  :key="index"
                >
                  {{ item }}
                </li>
              </ul>
              <ol
                v-else-if="section.speakers?.length"
                class="poster-speakers"
              >
                <li
                  v-for="(speaker, index) in section.speakers"
                  :key="index"
                >
                  <span>{{ speaker.name }}</span>
                  <strong>{{ t('inboxT10.summary.messageCount', { count: speaker.count }) }}</strong>
                </li>
              </ol>
              <div
                v-else-if="section.quotes?.length"
                class="poster-quotes"
              >
                <figure
                  v-for="quote in section.quotes"
                  :key="quote.id"
                >
                  <blockquote>{{ quote.text }}</blockquote>
                  <figcaption v-if="quote.speaker">
                    {{ quote.speaker }}
                  </figcaption>
                </figure>
              </div>
              <p
                v-else
                class="poster-empty"
              >
                {{ t('inboxT10.summary.noHighlights') }}
              </p>
            </section>
          </div>
        </div>

        <footer class="poster-footer">
          <h3>{{ t('inboxT10.summary.headline') }}</h3>
          <p>{{ poster.headline }}</p>
        </footer>
      </article>
    </div>
    <template #footer>
      <p
        v-if="exportFailed"
        role="alert"
      >
        {{ t('inboxT10.summary.pngFailed') }}
      </p>
      <el-button
        v-if="isExtractive"
        :icon="RefreshRight"
        @click="generateSummary"
      >
        {{ t('inboxT10.summary.retryAi') }}
      </el-button>
      <el-button
        v-if="poster"
        :icon="Download"
        @click="downloadMarkdown"
      >
        {{ t('inboxT10.summary.downloadMarkdown') }}
      </el-button>
      <el-button
        v-if="poster"
        type="primary"
        :icon="Download"
        :loading="exportingPng"
        @click="downloadPng"
      >
        {{ t('inboxT10.summary.downloadPng') }}
      </el-button>
      <el-button @click="emit('update:modelValue', false)">
        {{ t('inboxT10.summary.close') }}
      </el-button>
    </template>
  </el-dialog>
</template>

<script setup>
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { ChatDotRound, ChatLineRound, Download, Loading, RefreshRight } from '@element-plus/icons-vue'
import { useI18n } from 'vue-i18n'
import { inboxApi } from '@/api/inbox'

const props = defineProps({
  modelValue: Boolean,
  conversationId: { type: Number, default: undefined }
})
const emit = defineEmits(['update:modelValue'])
const { t, locale } = useI18n()
const poster = ref(null)
const posterElement = ref(null)
const exportingPng = ref(false)
const exportFailed = ref(false)
const loading = ref(false)
const status = ref(0)
let summaryRequest

const statusMessage = computed(() => {
  switch (status.value) {
    case 403:
    case 404:
      return t('inboxT10.summary.forbidden')
    case 409:
      return t('inboxT10.summary.empty')
    case 422:
      return t('inboxT10.summary.noText')
    case 503:
      return t('inboxT10.summary.unavailable')
    default:
      return t('inboxT10.summary.failed')
  }
})
const canRetry = computed(() => ![403, 404, 409, 422].includes(status.value))
const isExtractive = computed(() => poster.value?.generation_mode === 'extractive')
const coverage = computed(() => {
  const summary = poster.value
  if (!summary) return ''
  return t(isExtractive.value ? 'inboxT10.summary.extractiveCoverage' : 'inboxT10.summary.coverage', {
    count: summary.message_count,
    total: summary.total_messages,
    texts: summary.text_count,
    participants: summary.participant_count
  })
})
const fallbackNotice = computed(() => {
  const reasons = {
    input_budget: 'inboxT10.summary.reasonBudget',
    busy: 'inboxT10.summary.reasonBusy',
    timeout: 'inboxT10.summary.reasonTimeout',
    invalid_output: 'inboxT10.summary.reasonOutput'
  }
  const key = poster.value?.fallback_reason
  const reason = Object.hasOwn(reasons, key) ? reasons[key] : 'inboxT10.summary.reasonUnavailable'
  return `${t('inboxT10.summary.extractive')} ${t(reason)}`
})

const dateRange = computed(() => {
  if (!poster.value?.started_at || !poster.value?.ended_at) return ''
  const start = new Date(poster.value.started_at)
  const end = new Date(poster.value.ended_at)
  return new Intl.DateTimeFormat(locale.value, { dateStyle: 'medium', timeStyle: 'short' }).formatRange(start, end)
})

const columns = computed(() => {
  const summary = poster.value
  return [
    [
      { number: '1', tone: 'blue', title: t('inboxT10.summary.overview'), text: summary.overview },
      { number: '3', tone: 'amber', title: t('inboxT10.summary.speakers'), speakers: summary.active_speakers },
      { number: '4', tone: 'green', title: t('inboxT10.summary.quotes'), quotes: summary.quotes }
    ],
    [
      { number: '2', tone: 'violet', title: t('inboxT10.summary.topics'), items: summary.topics },
      { number: '5', tone: 'teal', title: t('inboxT10.summary.mood'), text: summary.mood },
      { number: '6', tone: 'violet', title: t('inboxT10.summary.watch'), items: summary.watch_items },
      { number: '7', tone: 'green', title: t('inboxT10.summary.decisions'), items: summary.decisions }
    ]
  ]
})

function summaryBulletLines(items) {
  if (!items?.length) return [t('inboxT10.summary.noHighlights')]
  return items.map((item) => `- ${item}`)
}

function summaryMarkdown() {
  const summary = poster.value
  if (!summary) return ''
  const lines = [`# ${summary.title || t('inboxT10.summary.title')}`, '']
  lines.push(`> ${summary.is_group ? t('inboxT10.summary.group') : t('inboxT10.summary.direct')}`)
  if (summary.model) lines.push(`> ${summary.model}`)
  if (dateRange.value) lines.push(`> ${t('inboxT10.summary.range', { range: dateRange.value })}`)
  lines.push(`> ${coverage.value}`)
  if (isExtractive.value) lines.push(`> ${fallbackNotice.value}`)
  lines.push('')

  const quoteLines = []
  for (const quote of summary.quotes ?? []) {
    quoteLines.push(`> ${quote.text.replace(/\n/g, '\n> ')}`)
    if (quote.speaker) quoteLines.push('>', `> — ${quote.speaker}`)
    quoteLines.push('')
  }

  const sections = [
    [t('inboxT10.summary.overview'), [summary.overview || t('inboxT10.summary.noHighlights')]],
    [t('inboxT10.summary.topics'), summaryBulletLines(summary.topics)],
    [t('inboxT10.summary.speakers'), summaryBulletLines((summary.active_speakers ?? []).map((speaker) => `${speaker.name} (${t('inboxT10.summary.messageCount', { count: speaker.count })})`))],
    [t('inboxT10.summary.quotes'), quoteLines.length ? quoteLines : [t('inboxT10.summary.noHighlights')]],
    [t('inboxT10.summary.mood'), [summary.mood || t('inboxT10.summary.noHighlights')]],
    [t('inboxT10.summary.watch'), summaryBulletLines(summary.watch_items)],
    [t('inboxT10.summary.decisions'), summaryBulletLines(summary.decisions)]
  ]
  for (const [heading, body] of sections) {
    lines.push(`## ${heading}`, '', ...body, '')
  }
  lines.push(`## ${t('inboxT10.summary.headline')}`, '', `**${summary.headline}**`, '')
  return lines.join('\n')
}

function summaryFileName(extension) {
  const now = new Date()
  const stamp = `${now.getFullYear()}${String(now.getMonth() + 1).padStart(2, '0')}${String(now.getDate()).padStart(2, '0')}`
  const baseName = (poster.value?.title || t('inboxT10.summary.title'))
    .replace(/[\\/:*?"<>|\s]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 40)
  return `${baseName || 'conversation-summary'}-${stamp}.${extension}`
}

function downloadMarkdown() {
  const markdown = summaryMarkdown()
  if (!markdown) return
  const blob = new Blob([markdown], { type: 'text/markdown;charset=utf-8' })
  downloadBlob(blob, 'md')
}

async function downloadPng() {
  const element = posterElement.value
  if (!element || exportingPng.value) return
  exportingPng.value = true
  exportFailed.value = false
  try {
    const { toBlob } = await import('html-to-image')
    const image = await toBlob(element, { pixelRatio: 2, skipFonts: true })
    if (posterElement.value !== element) return
    if (image) downloadBlob(image, 'png')
    else exportFailed.value = true
  } catch {
    if (posterElement.value === element) exportFailed.value = true
  } finally {
    if (posterElement.value === element) exportingPng.value = false
  }
}

function downloadBlob(blob, extension) {
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = summaryFileName(extension)
  document.body.appendChild(link)
  link.click()
  link.remove()
  URL.revokeObjectURL(url)
}

async function generateSummary() {
  summaryRequest?.abort()
  summaryRequest = undefined
  poster.value = null
  exportingPng.value = false
  exportFailed.value = false
  status.value = 0
  loading.value = props.modelValue && !!props.conversationId
  if (!loading.value) return

  const request = new AbortController()
  summaryRequest = request
  try {
    const language = locale.value.startsWith('en') ? 'en' : 'zh'
    const summary = await inboxApi.generateConversationSummary(props.conversationId, language, request.signal)
    if (summaryRequest === request) poster.value = summary
  } catch (error) {
    if (summaryRequest === request) status.value = error?.status ?? 0
  } finally {
    if (summaryRequest === request) {
      summaryRequest = undefined
      loading.value = false
    }
  }
}

watch(() => [props.modelValue, props.conversationId, locale.value], generateSummary)
onBeforeUnmount(() => {
  summaryRequest?.abort()
  summaryRequest = undefined
})
</script>

<style scoped>
.poster-fallback {
  padding: 10px 12px;
  border-left: 3px solid #986500;
  background: #fff7e5;
  color: #674600;
  font-size: 13px;
  line-height: 1.6;
}
.summary-state {
  display: grid;
  justify-items: center;
  align-content: center;
  min-height: 200px;
  padding: 16px;
  text-align: center;
}
.summary-state .el-icon {
  color: var(--el-color-primary);
  font-size: 24px;
  animation: summary-spin 1.2s linear infinite;
}
@keyframes summary-spin {
  to { transform: rotate(360deg); }
}
@media (prefers-reduced-motion: reduce) {
  .summary-state .el-icon { animation: none; }
}
.summary-scroll {
  max-height: 76dvh;
  overflow: auto;
  border-radius: 8px;
  overscroll-behavior: contain;
}
.summary-poster {
  background: #ecf5fe;
  color: #243857;
  font-size: 14px;
  line-height: 1.6;
  overflow-wrap: anywhere;
}
.poster-header {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 136px;
  align-items: center;
  gap: 12px;
  background: #c9e6ff;
  color: #122e60;
  padding: 24px 28px;
  border-bottom: 4px solid #afdaf8;
}
.poster-header h2 {
  margin: 2px 0 8px;
  font-size: 30px;
  font-weight: 800;
  line-height: 1.28;
}
.poster-kicker, .poster-model, .poster-meta { margin: 0; }
.poster-kicker { color: #225788; font-weight: 700; }
.poster-model {
  display: inline-block;
  max-width: 100%;
  margin-bottom: 6px;
  padding: 2px 9px;
  border-radius: 6px;
  background: #175bae;
  color: white;
  font-size: 12px;
  font-weight: 700;
}
.poster-meta { color: #234e79; font-size: 12px; }
.poster-art { position: relative; height: 102px; }
.poster-art .el-icon {
  position: absolute;
  width: 82px;
  height: 62px;
  border: 2px solid currentColor;
  border-radius: 14px;
  font-size: 32px;
}
.poster-art-back {
  right: 5px;
  top: 7px;
  color: #496fb9;
  background: #e4e5fb;
  transform: rotate(9deg);
}
.poster-art-front {
  left: 9px;
  bottom: 5px;
  color: #1b5a98;
  background: #f5fbff;
  transform: rotate(-8deg);
}
.poster-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
  padding: 14px;
}
.poster-column { display: grid; align-content: start; gap: 12px; }
.poster-card {
  min-width: 0;
  border: 1px solid var(--section-line);
  border-radius: 7px;
  background: var(--section-paper);
  padding: 12px 14px;
}
.poster-card--blue { --section-line: #b0cdec; --section-paper: #f8fbff; --section-ink: #22548e; }
.poster-card--violet { --section-line: #d6c6ef; --section-paper: #faf6ff; --section-ink: #654292; }
.poster-card--amber { --section-line: #edcc9b; --section-paper: #fffaee; --section-ink: #885015; }
.poster-card--green { --section-line: #c0dfc3; --section-paper: #f5fcf4; --section-ink: #256036; }
.poster-card--teal { --section-line: #b2dcd9; --section-paper: #f1fcfb; --section-ink: #22666a; }
.poster-card h3 {
  display: flex;
  align-items: center;
  gap: 6px;
  width: fit-content;
  max-width: 100%;
  margin: 0 0 8px;
  padding: 2px 9px 2px 4px;
  border-radius: 5px;
  background: var(--section-ink);
  color: white;
  font-size: 15px;
}
.poster-card h3 span {
  display: grid;
  flex: 0 0 22px;
  place-items: center;
  height: 22px;
  border-radius: 5px;
  background: rgb(255 255 255 / 20%);
  color: white;
  font-size: 12px;
}
.poster-card p, .poster-list, .poster-speakers, .poster-quotes figure, .poster-quotes blockquote { margin: 0; }
.poster-list { padding-inline-start: 20px; }
.poster-list li + li { margin-top: 5px; }
.poster-speakers { padding-inline-start: 20px; }
.poster-speakers li { padding: 3px 0; }
.poster-speakers strong { margin-inline-start: 8px; color: var(--section-ink); white-space: nowrap; }
.poster-quotes figure { border-inline-start: 2px solid var(--section-line); padding-inline-start: 9px; }
.poster-quotes figure + figure { margin-top: 8px; }
.poster-quotes figcaption { color: var(--section-ink); font-size: 12px; }
.poster-empty { color: #536482; }
.poster-footer { background: #153665; color: #fff4bf; padding: 16px 24px 20px; text-align: center; }
.poster-footer h3 { margin: 0 0 4px; color: #f8ce66; font-size: 13px; }
.poster-footer p { margin: 0; font-size: 18px; font-weight: 700; }
@media (max-width: 560px) {
  .poster-header { grid-template-columns: minmax(0, 1fr); padding: 18px; }
  .poster-header h2 { font-size: 24px; }
  .poster-art { display: none; }
  .poster-grid { grid-template-columns: minmax(0, 1fr); }
}
</style>
