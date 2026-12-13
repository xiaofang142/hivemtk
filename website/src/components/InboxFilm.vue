<script setup>
import { computed, onMounted, ref } from 'vue'
import filmUrl from '../assets/inbox-flight.mp4'
import coverUrl from '../assets/inbox-flight.jpg'

const chapters = [
  { start: 0, label: '集中收件', speaker: '顾客', message: '周六能到店试骑吗？', icon: 'M3 13l3-9h12l3 9v6H3z M3 13h5l2 3h4l2-3h5' },
  { start: 6, label: 'AI 辅助', speaker: 'AI 查到的营业时间', message: '周六 10:00–18:00 营业。', icon: 'M10 4q1 8 8 9-7 1-8 8-1-7-8-8 7-1 8-9ZM19 2v6m-3-3h6' },
  { start: 12, label: '人工跟进', speaker: '店员', message: '可以，周六上午 10 点见！', icon: 'M20 11v-1a8 8 0 1 0-16 0v4m0-4h3v7H4a2 2 0 0 1-2-2v-3a2 2 0 0 1 2-2Zm16 0h-3v7h3a2 2 0 0 0 2-2v-3a2 2 0 0 0-2-2Zm0 7q0 4-7 4h-2' },
]
const video = ref(null)
const elapsed = ref(0)
const duration = ref(18)
const playing = ref(false)
const unavailable = ref(false)
const activeChapter = computed(() => chapters.findLast(chapter => elapsed.value >= chapter.start))
const playbackLabel = computed(() => playing.value ? '暂停短片' : elapsed.value >= duration.value ? '重播短片' : '播放短片')

function formatTime(seconds) {
  return `0:${String(Math.floor(seconds)).padStart(2, '0')}`
}

async function play() {
  try {
    await video.value.play()
  } catch (error) {
    if (error.name === 'NotSupportedError') unavailable.value = true
  }
}

function seek(seconds) {
  elapsed.value = seconds
  if (!video.value.readyState && video.value.preload === 'none') {
    video.value.preload = 'auto'
    video.value.load()
  }
  video.value.currentTime = seconds
}

function chooseChapter(chapter) {
  seek(chapter.start)
  if (!window.matchMedia('(prefers-reduced-motion: reduce)').matches) play()
}

onMounted(() => {
  if (!window.matchMedia('(prefers-reduced-motion: reduce)').matches && !navigator.connection?.saveData) play()
})
</script>

<template>
  <figure class="film" :aria-label="$t('从顾客咨询到预约试骑')">
    <div class="scene">
      <video
        ref="video" :src="filmUrl" :poster="coverUrl" muted playsinline preload="none"
        aria-hidden="true" disablepictureinpicture
        @loadedmetadata="duration = video.duration"
        @timeupdate="elapsed = video.currentTime"
        @playing="playing = true" @pause="playing = false"
        @error="unavailable = true"
      />
      <div v-if="unavailable" class="transcript" role="status">
        <p v-for="chapter in chapters" :key="chapter.start">
          <strong>{{ $t(chapter.speaker) }}</strong> {{ $t(chapter.message) }}
        </p>
      </div>
      <template v-else>
        <div class="dialogue" :key="activeChapter.start">
          <span>{{ $t(activeChapter.speaker) }}</span>
          <b>{{ $t(activeChapter.message) }}</b>
        </div>
        <button type="button" class="toggle" :aria-label="$t(playbackLabel)" @click="playing ? video.pause() : play()">
          <svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true">
            <path v-if="playing" d="M5 4h5v16H5zm9 0h5v16h-5z" />
            <path v-else d="M6 3v18l15-9z" />
          </svg>
        </button>
        <div class="timeline" dir="ltr">
          <input type="range" min="0" :max="duration" step="0.1" :value="elapsed"
            :aria-label="$t('短片进度')" :aria-valuetext="formatTime(elapsed)"
            :style="{ '--progress': `${100 * elapsed / duration}%` }" @input="seek($event.target.valueAsNumber)" />
          <span>{{ formatTime(elapsed) }} / {{ formatTime(duration) }}</span>
        </div>
      </template>
    </div>
    <figcaption v-if="!unavailable">
      <button v-for="chapter in chapters" :key="chapter.start" type="button"
        :aria-current="chapter === activeChapter ? 'step' : undefined" @click="chooseChapter(chapter)">
        <svg viewBox="0 0 24 24" width="20" height="20" stroke="currentColor" fill="none" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
          <path :d="chapter.icon" />
        </svg>
        {{ $t(chapter.label) }}
      </button>
    </figcaption>
  </figure>
</template>

<style scoped>
.film { min-width: 0; container-type: inline-size; }
.scene {
  --inset: clamp(12px, 4cqw, 26px);
  position: relative;
  aspect-ratio: 5 / 4;
  isolation: isolate;
  background: #92ceff;
  border-radius: clamp(22px, 6cqw, 38px);
  overflow: hidden;
}
video, .scene::after, .toggle { position: absolute; inset: 0; width: 100%; height: 100%; }
.scene::after { content: ''; background: linear-gradient(transparent 78%, #0c293eaa); pointer-events: none; }
.dialogue, .transcript {
  position: absolute;
  left: 50%;
  bottom: 18%;
  transform: translateX(-50%);
  width: max-content;
  max-width: 92%;
  border-radius: 1.2em;
  padding: .68em 1.25em;
  font-size: clamp(.83rem, 3.35cqw, 1.25rem);
  background: white;
  line-height: 1.45;
  box-shadow: 0 5px 16px #10456021;
  text-wrap: balance;
  animation: appear .25s ease-out;
}
.dialogue::before { content: ''; position: absolute; inset-inline-start: 24px; bottom: -8px; border: 10px solid transparent; border-top: 14px solid white; border-bottom: none; }
.dialogue span { display: block; color: var(--text-muted); font-size: .76em; font-weight: 700; }
.transcript { max-height: 88%; overflow: auto; bottom: 6%; z-index: 1; }
.transcript p + p { margin-top: .6em; }
@keyframes appear { from { opacity: 0; translate: 0 6px; } }
.toggle { display: flex; align-items: end; padding: 0 0 3.25% var(--inset); direction: ltr; z-index: 1; }
.toggle:focus-visible { outline: 3px solid white; outline-offset: -5px; border-radius: inherit; }
.toggle svg { width: clamp(32px, 8cqw, 48px); aspect-ratio: 1; padding: 1.9%; background: white; border-radius: 50%; }
.toggle:hover svg { background: var(--honey); }
.timeline { position: absolute; bottom: 3.25%; left: calc(var(--inset) + clamp(32px, 8cqw, 48px) + 14px); right: var(--inset); display: flex; gap: 3%; align-items: center; height: clamp(32px, 8cqw, 48px); z-index: 2; }
.timeline span { font: 600 clamp(.65rem, 2.6cqw, .82rem) var(--font-mono); color: white; white-space: nowrap; }
input { min-width: 0; flex: 1; cursor: pointer; appearance: none; height: 100%; background: linear-gradient(to right, white var(--progress), #ffffff70 var(--progress)) center / 100% 4px no-repeat; }
input::-webkit-slider-thumb { appearance: none; width: 12px; height: 12px; border-radius: 100%; background: white; }
input::-moz-range-thumb { width: 12px; height: 12px; border: none; border-radius: 100%; background: white; }
figcaption { display: grid; grid-template-columns: repeat(3, 1fr); margin-top: 14px; gap: 4px; }
figcaption button { display: flex; align-items: center; justify-content: center; gap: .55em; font-size: clamp(.81rem, 3cqw, .96rem); font-weight: 600; min-height: 44px; padding: 6px; color: var(--text-muted); border-radius: 30px; }
figcaption button:hover { color: var(--text); background: var(--bg-subtle); }
figcaption button[aria-current] { background: #fff0bb; color: var(--text); }
figcaption svg { flex: none; }
@container (max-width: 420px) {
  figcaption button { flex-direction: column; gap: 3px; border-radius: 15px; }
  .dialogue { bottom: max(20%, 52px); }
}
</style>
