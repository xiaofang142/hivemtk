<script setup>
import PageHeader from '../components/PageHeader.vue'
import { modulesPage as page, moduleCatalog } from '../config/content.js'
import { moduleNames } from '../config/moduleCatalog.js'

const baseModules = moduleCatalog.filter((m) => m.category === 'base')
const paidModules = moduleCatalog.filter((m) => m.category === 'paid')
</script>

<template>
  <div>
    <PageHeader
      :kicker="page.kicker"
      :title="page.title"
      :gradient-index="page.gradientIndex"
      :subtitle="page.subtitle"
      :breadcrumbs="[{ label: '首页', href: '/' }, { label: '功能模块' }]"
    />

    <section class="mod-stats">
      <div class="container stats-grid">
        <div v-for="s in page.stats" :key="s.label" class="stat-card">
          <div class="stat-value">{{ s.value }}</div>
          <div class="stat-label">{{ $t(s.label) }}</div>
          <div class="stat-sub">{{ $t(s.sub) }}</div>
        </div>
      </div>
    </section>

    <section class="mod-modes">
      <div class="container">
        <h2 class="section-title">{{ $t(page.modeTitle) }}</h2>
        <div class="mode-grid">
          <div v-for="m in page.modes" :key="m.title" class="mode-card">
            <h3>{{ $t(m.title) }}</h3>
            <p>{{ $t(m.desc) }}</p>
          </div>
        </div>
      </div>
    </section>

    <section class="mod-list">
      <div class="container">
        <div class="list-head">
          <h2 class="section-title">{{ $t(page.baseTitle) }}</h2>
          <p class="section-desc">{{ $t(page.baseDesc) }}</p>
        </div>
        <div class="module-grid">
          <article v-for="m in baseModules" :key="m.key" class="module-card">
            <div class="module-top">
              <span class="module-key">{{ m.key }}</span>
              <span class="module-badge base">{{ $t('基础') }}</span>
            </div>
            <h3>{{ $t(m.name) }}</h3>
            <p>{{ $t(m.summary) }}</p>
            <div class="module-deps">
              <span class="deps-label">{{ $t('依赖') }}</span>
              <span>{{ m.depends.length ? m.depends.map(d => $t(moduleNames[d])).join(' / ') : '-' }}</span>
            </div>
          </article>
        </div>

        <div class="list-head paid-head">
          <h2 class="section-title">{{ $t(page.paidTitle) }}</h2>
          <p class="section-desc">{{ $t(page.paidDesc) }}</p>
        </div>
        <div class="module-grid">
          <article v-for="m in paidModules" :key="m.key" class="module-card">
            <div class="module-top">
              <span class="module-key">{{ m.key }}</span>
              <span class="module-badge">{{ $t('可选') }}</span>
            </div>
            <h3>{{ $t(m.name) }}</h3>
            <p>{{ $t(m.summary) }}</p>
            <div class="module-deps">
              <span class="deps-label">{{ $t('依赖') }}</span>
              <span>{{ m.depends.map(d => $t(moduleNames[d])).join(' / ') }}</span>
            </div>
          </article>
        </div>
      </div>
    </section>

    <section class="mod-notes">
      <div class="container">
        <h2 class="section-title">{{ $t(page.priceTitle) }}</h2>
        <p class="section-desc">{{ $t(page.priceDesc) }}</p>
        <div class="note-grid">
          <div v-for="item in page.priceItems" :key="item.title" class="note-card">
            <h3>{{ $t(item.title) }}</h3>
            <p>{{ $t(item.desc) }}</p>
          </div>
        </div>
        <p class="dep-note">{{ $t(page.depNote) }}</p>
      </div>
    </section>
  </div>
</template>

<style scoped>
.mod-stats { padding: 40px 0; border-bottom: 1px solid var(--border); }
.stats-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(160px, 1fr)); gap: 14px; }
.stat-card { background: var(--bg-card); border: 1px solid var(--border); border-radius: 14px; padding: 18px; }
.stat-value { font-family: var(--font-display); font-size: 1.8rem; color: var(--text); font-weight: 700; }
.stat-label { color: var(--text); font-size: 0.9rem; margin-top: 4px; }
.stat-sub { color: var(--muted); font-size: 0.78rem; margin-top: 2px; }
.mod-modes, .mod-list, .mod-notes { padding: 72px 0; }
.mod-modes, .mod-notes { background: var(--bg-card); border-top: 1px solid var(--border); border-bottom: 1px solid var(--border); }
.section-title { font-family: var(--font-display); font-size: clamp(1.6rem, 3vw, 2.4rem); margin: 0 0 10px; }
.section-desc { color: var(--text-secondary); line-height: 1.8; margin: 0 0 24px; max-width: 760px; }
.mode-grid, .note-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(240px, 1fr)); gap: 14px; }
.mode-card, .note-card { padding: 20px; border: 1px solid var(--border); border-radius: 14px; background: var(--bg); }
.mode-card h3, .note-card h3, .module-card h3 { margin: 0 0 8px; font-size: 1rem; }
.mode-card p, .note-card p, .module-card p { margin: 0; color: var(--text-secondary); line-height: 1.7; font-size: 0.9rem; }
.list-head { margin-bottom: 18px; }
.paid-head { margin-top: 42px; }
.module-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(240px, 1fr)); gap: 14px; }
.module-card { padding: 18px; background: var(--bg-card); border: 1px solid var(--border); border-radius: 14px; }
.module-top { display: flex; align-items: center; justify-content: space-between; gap: 8px; margin-bottom: 10px; }
.module-key { font-family: var(--font-mono); font-size: 0.74rem; color: var(--muted); }
.module-badge { font-size: 0.72rem; font-weight: 700; padding: 4px 8px; border-radius: 999px; background: rgba(255,255,255,0.06); color: var(--text-secondary); }
.module-badge.base { color: var(--primary); background: var(--primary-soft); }
.module-deps { margin-top: 12px; padding-top: 12px; border-top: 1px solid var(--border); font-size: 0.8rem; color: var(--text-secondary); display: flex; gap: 8px; line-height: 1.6; }
.deps-label { color: var(--muted); flex-shrink: 0; }
.dep-note { margin-top: 20px; color: var(--muted); font-size: 0.86rem; }
</style>
