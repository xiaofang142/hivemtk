<script setup>
import { useSite } from '../composables/useSite.js'
const { hero } = useSite()
</script>

<template>
  <section class="hero" id="hero">
    <div class="container hero-body">
      <div class="hero-content">
        <div class="eyebrow">
          <span v-for="tag in hero.eyebrow" :key="tag.text" class="tag" :class="tag.type">{{ tag.text }}</span>
        </div>
        <h1 class="hero-title">
          <template v-for="(line, i) in hero.title" :key="i">
            <span v-if="i === hero.gradientIndex" class="ink-mark">{{ line }}</span>
            <template v-else>{{ line }}</template>
            <br v-if="i < hero.title.length - 1" />
          </template>
        </h1>
        <p class="hero-desc">{{ hero.description }}</p>
        <div class="hero-actions">
          <a :href="hero.primaryCta.href" class="btn btn-primary">{{ hero.primaryCta.text }}</a>
          <a :href="hero.secondaryCta.href" class="btn btn-ghost">{{ hero.secondaryCta.text }}</a>
          <a v-if="hero.cloudCta" :href="hero.cloudCta.href" class="btn btn-ghost">{{ hero.cloudCta.text }}</a>
        </div>
        <div class="hero-stats">
          <div v-for="s in hero.stats" :key="s.label" class="stat">
            <div class="stat-value">{{ s.value }}</div>
            <div class="stat-label">{{ s.label }}</div>
            <div class="stat-sub">{{ s.sub }}</div>
          </div>
        </div>
      </div>

      <div class="hero-panel">
        <div class="panel-card">
          <div class="panel-head">
            <span class="panel-kicker">{{ $t('技术焦点') }}</span>
            <span class="panel-status">{{ $t('基于当前代码') }}</span>
          </div>
          <h2 class="panel-title">{{ $t('统一消息总线与可核对接口') }}</h2>
          <p class="panel-desc">{{ $t('从接入鉴权、协议归一、消息落库到 outbox 投递回执，关键链路均可在 user-server 源码中核对。') }}</p>
          <div class="panel-items">
            <div v-for="d in hero.differentiators" :key="d.title" class="panel-item">
              <div class="panel-item-icon">{{ d.icon }}</div>
              <div>
                <div class="panel-item-title">{{ d.title }}</div>
                <div class="panel-item-desc">{{ d.desc }}</div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped>
.hero { padding: 88px 0 72px; background: radial-gradient(ellipse at top, rgba(var(--primary-rgb,99,102,241),0.12), transparent 55%), var(--bg); }
.hero-body { display: grid; grid-template-columns: minmax(0, 1.15fr) minmax(0, 0.85fr); gap: 36px; align-items: center; }
.eyebrow { display: flex; flex-wrap: wrap; gap: 8px; margin-bottom: 18px; }
.tag { font-size: 0.74rem; font-weight: 700; letter-spacing: 0.04em; padding: 6px 10px; border-radius: 999px; border: 1px solid var(--border); color: var(--text-secondary); background: rgba(255,255,255,0.02); }
.tag.primary { color: var(--primary); background: var(--primary-soft); border-color: transparent; }
.hero-title { font-family: var(--font-display); font-size: clamp(2.2rem, 5vw, 4.2rem); line-height: 1.08; margin: 0 0 18px; letter-spacing: -0.03em; }
.ink-mark { color: var(--primary); }
.hero-desc { color: var(--text-secondary); line-height: 1.9; font-size: 1rem; margin: 0 0 24px; max-width: 720px; }
.hero-actions { display: flex; gap: 12px; flex-wrap: wrap; margin-bottom: 28px; }
.hero-stats { display: grid; grid-template-columns: repeat(4, minmax(0,1fr)); gap: 12px; }
.stat { padding: 14px; border: 1px solid var(--border); border-radius: 14px; background: rgba(255,255,255,0.02); }
.stat-value { font-family: var(--font-mono); font-size: 1.2rem; font-weight: 700; color: var(--text); }
.stat-label { font-size: 0.84rem; color: var(--text-secondary); margin-top: 4px; }
.stat-sub { font-size: 0.74rem; color: var(--muted); margin-top: 2px; }
.panel-card { background: var(--bg-card); border: 1px solid var(--border); border-radius: 20px; padding: 24px; box-shadow: var(--shadow); }
.panel-head { display: flex; justify-content: space-between; gap: 12px; align-items: center; margin-bottom: 14px; }
.panel-kicker { font-size: 0.74rem; font-weight: 700; color: var(--primary); letter-spacing: 0.08em; text-transform: uppercase; }
.panel-status { font-size: 0.74rem; color: var(--muted); font-family: var(--font-mono); }
.panel-title { font-family: var(--font-display); font-size: 1.6rem; line-height: 1.3; margin: 0 0 10px; }
.panel-desc { color: var(--text-secondary); line-height: 1.8; margin: 0 0 18px; font-size: 0.92rem; }
.panel-items { display: flex; flex-direction: column; gap: 10px; }
.panel-item { display: flex; gap: 12px; padding: 12px; border: 1px solid var(--border); border-radius: 12px; background: rgba(255,255,255,0.02); }
.panel-item-icon { width: 34px; height: 34px; border-radius: 10px; display: grid; place-items: center; font-family: var(--font-mono); font-size: 0.74rem; font-weight: 700; color: var(--primary); background: var(--primary-soft); flex-shrink: 0; }
.panel-item-title { font-size: 0.9rem; font-weight: 600; color: var(--text); margin-bottom: 2px; }
.panel-item-desc { font-size: 0.82rem; color: var(--text-secondary); line-height: 1.6; }
@media (max-width: 980px) { .hero-body { grid-template-columns: 1fr; } }
@media (max-width: 640px) { .hero-stats { grid-template-columns: repeat(2, minmax(0,1fr)); } }
</style>
