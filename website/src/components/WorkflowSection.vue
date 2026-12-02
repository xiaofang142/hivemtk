<script setup>
import { useSite } from '../composables/useSite.js'
const { workflowSection: section } = useSite()
</script>

<template>
  <section class="section workflow" id="workflow">
    <div class="container">
      <header class="workflow-head">
        <div class="head-meta">
          <span class="tag-line">{{ section.tag }}</span>
          <span class="head-counter">
            <span class="counter-num">{{ String(section.steps.length).padStart(2, '0') }}</span>
            <span class="counter-label">{{ $t('个处理阶段') }}</span>
          </span>
        </div>
        <h2 class="workflow-title">
          <template v-for="(line, index) in section.title" :key="index">
            <span v-if="index === section.gradientIndex" class="ink-mark">{{ line }}</span>
            <template v-else>{{ line }}</template>
            <br v-if="index < section.title.length - 1" />
          </template>
        </h2>
        <p class="workflow-subtitle">{{ section.subtitle }}</p>
      </header>

      <div class="workflow-track">
        <article v-for="(step, i) in section.steps" :key="step.title" class="step-card">
          <div class="step-index">{{ String(i + 1).padStart(2, '0') }}</div>
          <h3 class="step-title">{{ step.title }}</h3>
          <p class="step-desc">{{ step.description }}</p>
          <ul v-if="step.points?.length" class="step-points">
            <li v-for="p in step.points" :key="p">{{ p }}</li>
          </ul>
        </article>
      </div>
    </div>
  </section>
</template>

<style scoped>
.workflow { padding: 96px 0; background: var(--bg); }
.workflow-head { margin-bottom: 36px; }
.head-meta { display: flex; align-items: center; gap: 12px; margin-bottom: 14px; }
.tag-line { font-size: 0.76rem; font-weight: 700; letter-spacing: 0.08em; text-transform: uppercase; color: var(--primary); }
.head-counter { display: inline-flex; align-items: baseline; gap: 6px; color: var(--muted); font-size: 0.78rem; }
.counter-num { font-family: var(--font-mono); font-size: 1rem; color: var(--text); font-weight: 700; }
.workflow-title { font-family: var(--font-display); font-size: clamp(1.8rem, 4vw, 3rem); line-height: 1.2; margin-bottom: 12px; }
.ink-mark { color: var(--primary); }
.workflow-subtitle { color: var(--text-secondary); line-height: 1.8; max-width: 760px; }
.workflow-track { display: grid; grid-template-columns: repeat(auto-fit, minmax(240px, 1fr)); gap: 16px; }
.step-card { background: var(--bg-card); border: 1px solid var(--border); border-radius: 16px; padding: 20px; }
.step-index { font-family: var(--font-mono); font-size: 0.8rem; color: var(--primary); font-weight: 700; margin-bottom: 10px; }
.step-title { font-size: 1.02rem; margin: 0 0 8px; color: var(--text); }
.step-desc { margin: 0 0 12px; color: var(--text-secondary); font-size: 0.9rem; line-height: 1.7; }
.step-points { margin: 0; padding-left: 18px; color: var(--text-secondary); font-size: 0.86rem; line-height: 1.7; }
.step-points li { margin-bottom: 4px; }
</style>
