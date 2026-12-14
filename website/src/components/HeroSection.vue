<script setup>
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { hero } from '../config/content.js'
import { demoAgents } from '../config/inboxDemo.js'
import filmUrl from '../../concepts/2026-12-customer-next-step/dusk.mp4'
import coverUrl from '../../concepts/2026-12-customer-next-step/dusk.jpg'

const chapterSeconds = 5
const video = ref(null)
const elapsed = ref(0)
const playing = ref(false)
const unavailable = ref(false)
const activeChapter = computed(() => Math.min(Math.floor(elapsed.value / chapterSeconds), demoAgents.length - 1))
const playbackLabel = computed(() => playing.value ? '暂停短片' : elapsed.value >= 15 ? '重播短片' : '播放短片')
let reducedMotion
let filmObserver
let resumeOnEntry = true

function chapterProgress(index) {
  return `${Math.max(0, Math.min(1, elapsed.value / chapterSeconds - index)) * 100}%`
}

async function play() {
  try {
    await video.value.play()
  } catch (error) {
    if (error.name === 'NotSupportedError') unavailable.value = true
  }
}

function showChapter(index) {
  const film = video.value
  if (!film.readyState && film.preload === 'none') {
    film.preload = 'auto'
    film.load()
  }
  elapsed.value = index * chapterSeconds
  film.currentTime = elapsed.value
  if (!reducedMotion.matches) play()
}

function pauseForReducedMotion() {
  if (reducedMotion.matches) {
    resumeOnEntry = false
    video.value?.pause()
  }
}

onMounted(() => {
  reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)')
  reducedMotion.addEventListener('change', pauseForReducedMotion)
  resumeOnEntry = !reducedMotion.matches && !navigator.connection?.saveData
  filmObserver = new IntersectionObserver(([entry]) => {
    const film = video.value
    if (!film) return
    if (entry.intersectionRatio >= 0.35 && resumeOnEntry) {
      resumeOnEntry = false
      play()
    } else if (!entry.isIntersecting && !film.paused) {
      resumeOnEntry = true
      film.pause()
    }
  }, { threshold: [0, 0.35] })
  if (video.value) filmObserver.observe(video.value)
})
onUnmounted(() => {
  filmObserver.disconnect()
  reducedMotion.removeEventListener('change', pauseForReducedMotion)
})
</script>

<template>
  <section class="cinema film">
    <div class="landscape" :style="{ backgroundImage: `url(${coverUrl})` }">
      <video v-if="!unavailable" ref="video" :poster="coverUrl" :src="filmUrl" preload="none" muted playsinline
        aria-hidden="true" disablepictureinpicture @timeupdate="elapsed = video.currentTime"
        @playing="playing = true" @pause="playing = false" @error="unavailable = true" />
      <blockquote>{{ $t('想买辆轻便的通勤车，') }}<br>{{ $t('预算三千，周六能试骑吗？') }}</blockquote>
    </div>
    <div class="frame pitch">
      <p class="eyebrow">{{ $t('AI 私域运营系统') }}</p>
      <h2>{{ $t(hero.title[0]) }}<br><em>{{ $t(hero.title[1]) }}</em></h2>
      <p class="intro">{{ $t('一个收件箱，三个 AI 智能体。') }}<br>{{ $t(hero.description) }}</p>
      <a class="pill primary" href="#inbox">{{ $t('换条咨询试试') }}
        <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 3v17m-7-7 7 7 7-7" /></svg>
      </a>
    </div>
    <figure class="frame chapters" :aria-label="$t('三个智能体如何处理试骑咨询')">
      <div class="transport">
        <button v-if="!unavailable" class="playback" type="button" :aria-label="$t(playbackLabel)" @click="playing ? video.pause() : play()">
          <svg viewBox="0 0 24 24" aria-hidden="true">
            <path v-if="playing" d="M8.5 6v12m7-12v12" stroke-width="3" />
            <path v-else-if="elapsed >= 15" d="M3 12a9 9 0 1 1 3 6.7M3 5v7h7" />
            <path v-else d="M7 5v14l12-7Z" fill="currentColor" />
          </svg>
        </button>
        <div>{{ $t('试骑咨询 · 演示') }}
          <span v-if="unavailable" class="clock">{{ $t('静态预览') }}</span>
          <span v-else class="clock" dir="ltr">00:{{ String(Math.floor(elapsed)).padStart(2, '0') }} / 00:15</span>
        </div>
      </div>
      <figcaption>
        <button v-for="(agent, index) in demoAgents" :key="agent.id" class="chapter" type="button"
          :disabled="unavailable" :aria-current="activeChapter === index ? 'step' : undefined"
          :style="{ '--progress': chapterProgress(index) }" @click="showChapter(index)">
          <strong><svg viewBox="0 0 24 24" aria-hidden="true"><path :d="agent.icon" /></svg>{{ $t(agent.label) }}</strong>
          <span>{{ $t(agent.summary) }}</span>
        </button>
      </figcaption>
    </figure>
  </section>
</template>

<style scoped src="../../concepts/2026-12-customer-next-step/concept.css"></style>
<style scoped>
figcaption { display: contents; }
.landscape { background-position: 73% 63%; background-size: cover; }
h2 { color: inherit; font-family: inherit; font-size: clamp(60px, min(6.45vw, 11.2vh), 120px); font-weight: 650; line-height: 1.2; letter-spacing: -.04em; margin: .29em 0 .28em -.035em; }
.playback { flex-shrink: 0; }
button { text-align: start; }
button:disabled { cursor: default; }
.clock { white-space: nowrap; }
h2:lang(en) { font-size: clamp(38px, min(4.7vw, 9.5vh), 104px); }
h2:lang(ja) { font-size: clamp(36px, min(4.1vw, 9vh), 88px); }
.cinema:dir(rtl) :is(h2, em, .eyebrow) { letter-spacing: normal; }
.cinema:dir(rtl) :is(.landscape, blockquote) { transform: scaleX(-1); }
blockquote:dir(rtl) { border-radius: 21px 21px 21px 3px; }
blockquote:dir(rtl)::after { left: 0; right: auto; transform: scaleX(-1); }
.chapter:dir(rtl)::before { left: auto; right: 0; }
@media (min-width: 1201px) {
  .chapter:last-child:dir(ltr), .chapter:first-child:dir(rtl) { padding-right: 12px; }
}
@media (min-width: 961px) and (max-width: 1200px) {
  .cinema { height: clamp(596px, calc(100svh - 68px), 69vw); }
}
@media (min-width: 741px) {
  blockquote:not(:lang(zh)) { top: auto; bottom: 60%; max-width: 24%; right: 28%; line-height: 1.45; }
  .intro { max-width: 47%; }
  .intro:lang(zh) { max-width: none; }
}
@media (min-width: 741px) and (max-width: 960px) {
  h2 { font-size: 6.8vw; }
  .landscape blockquote { right: 21%; max-width: 32%; }
}
@media (max-width: 740px) {
  .landscape { background-position: 85% 58%; }
  h2 { font-size: clamp(42px, 12vw, 66px); margin-block: 8px 12px; }
  h2:lang(en) { font-size: 10vw; }
  h2:lang(ja) { font-size: 8.8vw; }
  blockquote:not(:lang(zh)) { max-width: 49%; line-height: 1.35; font-size: 13px; }
  .chapter:not(:lang(zh)) { grid-template-columns: 38% 1fr; }
  .chapter:not(:lang(zh)) strong { font-size: 14px; }
  .transport div { flex-wrap: wrap; }
}
</style>
