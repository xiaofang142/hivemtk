<script setup>
import { useSite } from '../composables/useSite.js'
const { toolchainSection: section } = useSite()
</script>

<template>
  <section class="section toolchain" id="toolchain">
    <div class="container">
      <header class="toolchain-head">
        <div class="head-meta">
          <span class="tag-line">{{ section.tag }}</span>
          <span class="head-counter">
            <span class="counter-num">{{ String(section.layers.length).padStart(2, '0') }}</span>
            <span class="counter-label">{{ $t('层架构') }}</span>
          </span>
        </div>
        <h2 class="toolchain-title">
          <template v-for="(line, index) in section.title" :key="index">
            <span v-if="index === section.gradientIndex" class="ink-mark">{{ line }}</span>
            <template v-else>{{ line }}</template>
            <br v-if="index < section.title.length - 1" />
          </template>
        </h2>
        <p class="toolchain-subtitle">{{ section.subtitle }}</p>
      </header>

      <div class="layers-grid">
        <article v-for="l in section.layers" :key="l.id" class="layer-card">
          <div class="layer-top">
            <span class="layer-id">{{ l.id }}</span>
            <span class="layer-role">{{ l.role }}</span>
          </div>
          <h3>{{ l.name }}</h3>
          <p class="layer-source">{{ l.source }}</p>
          <ul>
            <li v-for="p in l.points" :key="p">{{ p }}</li>
          </ul>
        </article>
      </div>

      <div class="detail-grid">
        <article class="detail-card">
          <h3>{{ $t('关键机制') }}</h3>
          <div class="metrics">
            <div v-for="m in section.metrics" :key="m.label" class="metric">
              <div class="metric-value">{{ m.value }}</div>
              <div class="metric-label">{{ m.label }}</div>
            </div>
          </div>
          <div class="categories">
            <div v-for="c in section.categories" :key="c.name" class="category">
              <div class="category-head"><span class="category-name">{{ c.name }}</span><span class="category-count">{{ c.count }}</span></div>
              <p>{{ c.desc }}</p>
            </div>
          </div>
        </article>
        <article class="detail-card">
          <h3>{{ section.example.title }}</h3>
          <p class="example-desc">{{ section.example.desc }}</p>
          <pre><code>{{ section.example.code }}</code></pre>
        </article>
      </div>
    </div>
  </section>
</template>

<style scoped>
.toolchain { padding: 96px 0; background: var(--bg-card); border-top: 1px solid var(--border); border-bottom: 1px solid var(--border); }
.toolchain-head { margin-bottom: 36px; }
.head-meta { display: flex; align-items: center; gap: 12px; margin-bottom: 14px; }
.tag-line { font-size: 0.76rem; font-weight: 700; letter-spacing: 0.08em; text-transform: uppercase; color: var(--primary); }
.head-counter { display: inline-flex; align-items: baseline; gap: 6px; color: var(--muted); font-size: 0.78rem; }
.counter-num { font-family: var(--font-mono); font-size: 1rem; color: var(--text); font-weight: 700; }
.toolchain-title { font-family: var(--font-display); font-size: clamp(1.8rem, 4vw, 3rem); line-height: 1.2; margin-bottom: 12px; }
.ink-mark { color: var(--primary); }
.toolchain-subtitle { color: var(--text-secondary); line-height: 1.8; max-width: 760px; }
.layers-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(200px, 1fr)); gap: 14px; margin-bottom: 20px; }
.layer-card, .detail-card { background: var(--bg); border: 1px solid var(--border); border-radius: 14px; padding: 18px; }
.layer-top { display: flex; justify-content: space-between; gap: 8px; margin-bottom: 10px; }
.layer-id { font-family: var(--font-mono); font-size: 0.76rem; color: var(--primary); font-weight: 700; }
.layer-role { font-size: 0.74rem; color: var(--muted); }
.layer-card h3 { margin: 0 0 4px; font-size: 1rem; }
.layer-source { margin: 0 0 10px; color: var(--muted); font-size: 0.78rem; font-family: var(--font-mono); }
.layer-card ul { margin: 0; padding-left: 18px; color: var(--text-secondary); font-size: 0.86rem; line-height: 1.7; }
.detail-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(280px, 1fr)); gap: 14px; }
.detail-card h3 { margin: 0 0 14px; font-size: 1.05rem; }
.metrics { display: grid; grid-template-columns: repeat(2, minmax(0,1fr)); gap: 10px; margin-bottom: 14px; }
.metric { padding: 12px; border: 1px solid var(--border); border-radius: 10px; background: rgba(255,255,255,0.02); }
.metric-value { font-family: var(--font-mono); font-size: 0.82rem; color: var(--text); font-weight: 700; margin-bottom: 4px; word-break: break-word; }
.metric-label { font-size: 0.78rem; color: var(--muted); }
.categories { display: flex; flex-direction: column; gap: 10px; }
.category { padding: 12px; border: 1px solid var(--border); border-radius: 10px; }
.category-head { display: flex; justify-content: space-between; gap: 8px; margin-bottom: 4px; }
.category-name { font-size: 0.88rem; font-weight: 600; color: var(--text); }
.category-count { font-family: var(--font-mono); font-size: 0.78rem; color: var(--primary); }
.category p, .example-desc { margin: 0; color: var(--text-secondary); font-size: 0.86rem; line-height: 1.7; }
.example-desc { margin-bottom: 12px; }
pre { margin: 0; background: #0d1117; border: 1px solid var(--border); border-radius: 10px; padding: 14px; overflow-x: auto; }
pre code { font-family: var(--font-mono); font-size: 0.78rem; line-height: 1.7; color: #c9d1d9; }
</style>
