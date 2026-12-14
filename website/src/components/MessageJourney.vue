<script setup>
import { computed, onMounted, onUnmounted, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { demoAgents, demoInquiries } from '../config/inboxDemo.js'
import { channels, chapters, journeyAt, journeyDuration, notificationRoutes } from '../config/messageJourney.js'
import ChannelMark from './ChannelMark.vue'
import JourneyTracks from './JourneyTracks.vue'

const { t } = useI18n()
const inquiry = demoInquiries[1]
const section = ref(null)
const sectionInView = ref(false)
const conversation = ref(null)
const conversationInView = ref(false)
const diagram = ref(null)
const diagramInView = ref(false)
const source = shallowRef(channels[0])
const destination = shallowRef(notificationRoutes[1])
const seconds = ref(0)
const vertical = ref(false)
const visible = computed(() => conversationInView.value || diagramInView.value)
const playing = ref(false)
const reducedMotion = ref(false)
const stage = computed(() => journeyAt(seconds.value))
const finished = computed(() => seconds.value >= journeyDuration)
const progressText = {
  report: '小周发来一条试骑咨询。',
  bus: '核对账号、统一格式，去重后保存会话并分发。',
  agents: '正在查试骑时间，整理购车需求。',
  deliver: '正在通知店员跟进试骑。',
}
const outcomes = computed(() => ({
  reply: { title: '回复小周', mark: source.value },
  lead: { title: '通知店员', mark: destination.value },
  profile: { title: '客户画像' },
}))
const outreach = [{ id: 'sms', label: '短信' }, { id: 'email', label: '邮件' }, { id: 'card', label: '卡片' }]
const label = channel => /[\u4e00-\u9fff]/.test(channel.label) ? t(channel.label) : channel.label
const channelTitle = channel => channel.experimental ? `${label(channel)} · ${t('实验性')}` : label(channel)

let observer
let motionPreference
let narrowScreen
let animationFrame
let lastFrame

function advance(timestamp) {
  if (lastFrame !== undefined) seconds.value = Math.min(journeyDuration, seconds.value + (timestamp - lastFrame) / 1000)
  lastFrame = timestamp
  if (finished.value) playing.value = false
  else animationFrame = requestAnimationFrame(advance)
}

function syncPlayback() {
  cancelAnimationFrame(animationFrame)
  lastFrame = undefined
  if (playing.value && visible.value && !document.hidden) animationFrame = requestAnimationFrame(advance)
}

function restart() {
  seconds.value = 0
  playing.value = true
}

function changeRoute(channel, isNotification = false) {
  if (isNotification) destination.value = channel
  else source.value = channel
  if (!reducedMotion.value) restart()
}

function showChapter(start) {
  playing.value = false
  seconds.value = start
}

function syncMotion() {
  reducedMotion.value = motionPreference.matches
  if (reducedMotion.value) showChapter(journeyDuration)
}

function syncLayout() {
  vertical.value = narrowScreen.matches
}

watch([playing, visible], syncPlayback)
onMounted(() => {
  motionPreference = window.matchMedia('(prefers-reduced-motion: reduce)')
  narrowScreen = window.matchMedia('(max-width: 899px)')
  syncLayout()
  syncMotion()
  playing.value = !reducedMotion.value
  observer = new IntersectionObserver(entries => {
    for (const entry of entries) {
      if (entry.target === conversation.value) conversationInView.value = entry.intersectionRatio >= 0.35
      else if (entry.target === diagram.value) diagramInView.value = entry.intersectionRatio >= 0.35
      else sectionInView.value = entry.isIntersecting
    }
  }, { threshold: [0, 0.35] })
  observer.observe(section.value)
  observer.observe(conversation.value)
  observer.observe(diagram.value)
  motionPreference.addEventListener('change', syncMotion)
  narrowScreen.addEventListener('change', syncLayout)
  document.addEventListener('visibilitychange', syncPlayback)
})
onUnmounted(() => {
  observer.disconnect()
  cancelAnimationFrame(animationFrame)
  motionPreference.removeEventListener('change', syncMotion)
  narrowScreen.removeEventListener('change', syncLayout)
  document.removeEventListener('visibilitychange', syncPlayback)
})
</script>

<template>
  <section id="message-bus" ref="section" :class="{ 'in-view': sectionInView, running: playing && visible }" aria-labelledby="journey-title">
    <div class="flow-frame">
      <p class="kicker">{{ $t('消息总线') }} · {{ $t('试骑咨询 · 演示') }}</p>
      <div class="heading-row">
        <h1 id="journey-title">{{ $t('一条消息，') }}<em>{{ $t('怎样到店员手里？') }}</em></h1>
        <div class="playback">
          <button v-if="!finished" type="button" :aria-label="playing ? $t('暂停动画') : $t('继续播放动画')" @click="playing = !playing">
            <svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path :d="playing ? 'M6 4h4v16H6zm8 0h4v16h-4z' : 'M6 3v18l15-9Z'" /></svg>
          </button>
          <button type="button" :aria-label="$t('重播动画')" @click="restart">
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="2" aria-hidden="true"><path d="M3 5v6h6M3.3 11a9 9 0 1 1 2 7" /></svg>
          </button>
          <time dir="ltr">00:{{ String(Math.floor(seconds)).padStart(2, '0') }} / 00:15</time>
        </div>
      </div>
      <div ref="conversation" class="conversation" aria-live="polite">
        <div class="incoming">
          <strong><ChannelMark :channel="source" />{{ channelTitle(source) }} · {{ $t(inquiry.name) }}</strong>
          <p>{{ $t(inquiry.message) }}</p>
        </div>
        <div v-if="stage.completed.includes('reply')" class="reply">
          <strong>{{ $t('AI 回复') }} · {{ label(source) }}<ChannelMark :channel="source" /></strong>
          <p>{{ $t(inquiry.reply) }}</p>
        </div>
        <div v-if="stage.completed.includes('lead')" class="notification" :key="destination.id">
          <strong>
            <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M6 10a6 6 0 0 1 12 0v4l2 4H4l2-4ZM10 21h4M12 2v2M3 9q0-3 2-5m16 5q0-3-2-5" /></svg>
            {{ $t('AI 线索') }} · {{ $t('店员通知') }} · {{ label(destination) }}<ChannelMark :channel="destination" />
          </strong>
          <p>{{ $t(inquiry.lead) }}</p>
        </div>
        <p v-else class="progress-text" :key="stage.chapter">{{ $t(progressText[stage.chapter]) }}</p>
      </div>
      <div ref="diagram" class="diagram" :data-stage="stage.chapter">
        <JourneyTracks :seconds="seconds" :source-index="channels.indexOf(source)" :vertical="vertical" />
        <div class="sources" role="group" :aria-label="$t('选择消息来源')">
          <button v-for="channel in channels" :key="channel.id" type="button" :data-channel="channel.id"
            :aria-label="channelTitle(channel)" :aria-current="channel === source ? 'true' : undefined"
            :class="{ experimental: channel.experimental }" @click="changeRoute(channel)">
            <ChannelMark :channel="channel" />
            <span class="tooltip" aria-hidden="true">{{ channelTitle(channel) }}</span>
          </button>
        </div>
        <div class="hub" :class="{ active: seconds >= 3 }">
          <svg viewBox="0 0 120 128" aria-hidden="true">
            <path class="cell" d="M51 5Q60 0 69 5L106 26Q115 31 115 42V86Q115 97 106 102L69 123Q60 128 51 123L14 102Q5 97 5 86V42Q5 31 14 26Z" />
            <g transform="translate(38 25)" fill="currentColor">
              <path d="M21 19C19 9 14 3 8 4 1 5 0 14 6 18c4 3 11 2 15 1Zm2 0C25 9 30 3 36 4c7 1 8 10 2 14-4 3-11 2-15 1ZM10 23h24a14 14 0 0 1-1 5H11a14 14 0 0 1-1-5Zm3 8h18c-2 4-6 7-9 9-3-2-7-5-9-9Z" />
              <circle cx="22" cy="9" r="3.1" />
            </g>
          </svg>
          <b>{{ $t('消息总线') }}</b>
        </div>
        <div v-for="(agent, index) in demoAgents" :key="agent.id" class="lane" :style="{ '--lane': index }">
          <div class="processor" :class="{ active: seconds >= 6 }">
            <svg viewBox="0 0 24 24" aria-hidden="true"><path :d="agent.icon" /></svg>
            <b>{{ $t(agent.label) }}</b>
          </div>
          <div class="outcome" :class="{ complete: stage.completed.includes(agent.id) }">
            <div class="outcome-title">
              <ChannelMark v-if="outcomes[agent.id].mark" :channel="outcomes[agent.id].mark" />
              <svg v-else viewBox="0 0 24 24" aria-hidden="true"><path d="M4 4h16v16H4ZM8 9h8m-8 5h5" /></svg>
              <b>{{ $t(outcomes[agent.id].title) }}</b>
              <svg v-if="stage.completed.includes(agent.id)" class="check" viewBox="0 0 24 24" :aria-label="$t('已完成')" role="img"><path d="m4 12 5 5L20 6" /></svg>
            </div>
            <p v-if="outcomes[agent.id].mark">{{ label(outcomes[agent.id].mark) }}</p>
            <p v-else-if="stage.completed.includes('profile')">{{ $t('日常通勤，偏好轻便。') }}</p>
          </div>
        </div>
      </div>
      <div class="chapters" role="group" :aria-label="$t('动画章节')">
        <button v-for="chapter in chapters" :key="chapter.id" type="button" :data-chapter="chapter.id"
          :aria-current="chapter.id === stage.chapter ? 'step' : undefined" @click="showChapter(chapter.start)">
          <span><i :style="{ transform: `scaleX(${Math.max(0, Math.min(1, (seconds - chapter.start) / 3))})` }" /></span>
          {{ $t(chapter.label) }}
        </button>
      </div>
      <div class="options">
        <div class="routes" role="group" :aria-label="$t('选择店员通知方式')">
          <span>{{ $t('通知店员') }}</span>
          <button v-for="route in notificationRoutes" :key="route.id" type="button" :data-notify="route.id" :aria-label="label(route)"
            :aria-current="destination === route ? 'true' : undefined" @click="changeRoute(route, true)">
            <ChannelMark :channel="route" />
            <span class="tooltip" aria-hidden="true">{{ label(route) }}</span>
          </button>
          <strong>{{ label(destination) }}</strong>
        </div>
        <div class="outreach">
          <span>{{ $t('其他触达方式') }}</span>
          <span v-for="method in outreach" :key="method.id"><ChannelMark :channel="method" />{{ $t(method.label) }}</span>
        </div>
      </div>
      <p class="footnote"><i></i>{{ $t('标记为实验性渠道。点选图标可切换预设示例，实际收发和通知取决于渠道能力与账号配置。') }}</p>
    </div>
  </section>
</template>

<style scoped src="./messageJourney.css"></style>
