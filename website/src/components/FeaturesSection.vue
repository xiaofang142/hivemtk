<script setup>
import { useSite } from '../composables/useSite.js'

const { featuresSection } = useSite()

defineProps({
  hideHeader: { type: Boolean, default: false },
})
</script>

<template>
  <section class="features" id="features">
    <div class="container">
      <header v-if="!hideHeader" class="features-head">
        <div class="head-meta">
          <span class="tag-line">{{ featuresSection.tag }}</span>
          <span class="head-counter">
            <span class="counter-num">{{ String(featuresSection.features.length).padStart(2, '0') }}</span>
            <span class="counter-label">{{ $t('项能力') }}</span>
          </span>
        </div>
        <h2 class="features-title">
          <template v-for="(line, i) in featuresSection.title" :key="i">
            <span v-if="i === featuresSection.gradientIndex" class="ink-mark">{{ line }}</span>
            <template v-else>{{ line }}</template>
            <br v-if="i < featuresSection.title.length - 1" />
          </template>
        </h2>
        <p class="features-subtitle">{{ featuresSection.subtitle }}</p>
      </header>

      <div class="features-grid">
        <article v-for="(f, idx) in featuresSection.features" :key="f.id" class="feature-card" :id="f.id">
          <div class="card-top">
            <span class="card-index">{{ String(idx + 1).padStart(2, '0') }}</span>
            <span class="card-tag">{{ f.tag }}</span>
          </div>
          <h3 class="card-title">{{ f.title }}</h3>
          <p class="card-desc">{{ f.desc }}</p>
          <div class="card-highlights">
            <span v-for="h in f.highlights" :key="h" class="highlight">{{ h }}</span>
          </div>
        </article>
      </div>
    </div>
  </section>
</template>

<style scoped>
.features { padding: 96px 0; background: var(--bg); }
.features-head { margin-bottom: 36px; }
.head-meta { display: flex; align-items: center; gap: 12px; margin-bottom: 14px; }
.tag-line { font-size: 0.76rem; font-weight: 700; letter-spacing: 0.08em; text-transform: uppercase; color: var(--primary); }
.head-counter { display: inline-flex; align-items: baseline; gap: 6px; color: var(--muted); font-size: 0.78rem; }
.counter-num { font-family: var(--font-mono); font-size: 1rem; color: var(--text); font-weight: 700; }
.features-title { font-family: var(--font-display); font-size: clamp(1.8rem, 4vw, 3rem); line-height: 1.2; margin-bottom: 12px; }
.ink-mark { color: var(--primary); }
.features-subtitle { color: var(--text-secondary); line-height: 1.8; max-width: 760px; }
.features-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(260px, 1fr)); gap: 16px; }
.feature-card { background: var(--bg-card); border: 1px solid var(--border); border-radius: 16px; padding: 20px; }
.card-top { display: flex; align-items: center; justify-content: space-between; margin-bottom: 12px; }
.card-index { font-family: var(--font-mono); font-size: 0.78rem; color: var(--muted); }
.card-tag { font-size: 0.72rem; font-weight: 700; color: var(--primary); background: var(--primary-soft); padding: 4px 8px; border-radius: 999px; }
.card-title { margin: 0 0 8px; font-size: 1.02rem; color: var(--text); }
.card-desc { margin: 0 0 14px; color: var(--text-secondary); line-height: 1.7; font-size: 0.9rem; }
.card-highlights { display: flex; flex-wrap: wrap; gap: 8px; }
.highlight { font-size: 0.74rem; color: var(--text-secondary); border: 1px solid var(--border); background: rgba(255,255,255,0.02); padding: 4px 8px; border-radius: 999px; }
</style>
