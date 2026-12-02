<script setup>
import { useSite } from '../composables/useSite.js'
const { whyHiveMTK } = useSite()
</script>

<template>
  <section class="why" id="why">
    <div class="container">
      <header class="why-head">
        <div class="head-meta">
          <span class="tag-line">{{ whyHiveMTK.tag }}</span>
          <span class="head-counter">
            <span class="counter-num">{{ String(whyHiveMTK.pillars.length).padStart(2, '0') }}</span>
            <span class="counter-label">{{ $t('项技术特点') }}</span>
          </span>
        </div>
        <h2 class="why-title">
          <template v-for="(line, i) in whyHiveMTK.title" :key="i">
            <span v-if="i === whyHiveMTK.gradientIndex" class="ink-mark">{{ line }}</span>
            <template v-else>{{ line }}</template>
            <br v-if="i < whyHiveMTK.title.length - 1" />
          </template>
        </h2>
        <p class="why-subtitle">{{ whyHiveMTK.subtitle }}</p>
      </header>

      <div class="pillar-grid">
        <article v-for="(p, i) in whyHiveMTK.pillars" :key="p.title" class="pillar-card">
          <div class="pillar-icon">{{ p.icon || String(i + 1).padStart(2, '0') }}</div>
          <h3>{{ p.title }}</h3>
          <p>{{ p.desc }}</p>
        </article>
      </div>

      <div class="comparison">
        <div class="comparison-head">
          <h3>{{ whyHiveMTK.comparison.title }}</h3>
          <p>{{ whyHiveMTK.comparison.subtitle }}</p>
        </div>
        <div class="table-wrap">
          <table>
            <thead>
              <tr>
                <th v-for="h in whyHiveMTK.comparison.headers" :key="h">{{ h }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="row in whyHiveMTK.comparison.rows" :key="row[0]">
                <td v-for="(cell, ci) in row" :key="ci">{{ cell }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped>
.why { padding: 96px 0; background: var(--bg-card); border-top: 1px solid var(--border); border-bottom: 1px solid var(--border); }
.why-head { margin-bottom: 36px; }
.head-meta { display: flex; align-items: center; gap: 12px; margin-bottom: 14px; }
.tag-line { font-size: 0.76rem; font-weight: 700; letter-spacing: 0.08em; text-transform: uppercase; color: var(--primary); }
.head-counter { display: inline-flex; align-items: baseline; gap: 6px; color: var(--muted); font-size: 0.78rem; }
.counter-num { font-family: var(--font-mono); font-size: 1rem; color: var(--text); font-weight: 700; }
.why-title { font-family: var(--font-display); font-size: clamp(1.8rem, 4vw, 3rem); line-height: 1.2; margin-bottom: 12px; }
.ink-mark { color: var(--primary); }
.why-subtitle { color: var(--text-secondary); line-height: 1.8; max-width: 760px; }
.pillar-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(240px, 1fr)); gap: 14px; margin-bottom: 32px; }
.pillar-card { padding: 20px; background: var(--bg); border: 1px solid var(--border); border-radius: 14px; }
.pillar-icon { width: 36px; height: 36px; border-radius: 10px; display: grid; place-items: center; font-family: var(--font-mono); font-size: 0.78rem; font-weight: 700; color: var(--primary); background: var(--primary-soft); margin-bottom: 12px; }
.pillar-card h3 { margin: 0 0 8px; font-size: 1rem; }
.pillar-card p { margin: 0; color: var(--text-secondary); line-height: 1.7; font-size: 0.9rem; }
.comparison-head h3 { margin: 0 0 6px; font-size: 1.2rem; }
.comparison-head p { margin: 0 0 14px; color: var(--text-secondary); }
.table-wrap { overflow-x: auto; border: 1px solid var(--border); border-radius: 12px; }
table { width: 100%; border-collapse: collapse; font-size: 0.88rem; }
th, td { padding: 12px 14px; text-align: left; border-bottom: 1px solid var(--border); vertical-align: top; }
th { background: rgba(255,255,255,0.03); color: var(--text); font-weight: 600; }
td { color: var(--text-secondary); }
tr:last-child td { border-bottom: none; }
</style>
