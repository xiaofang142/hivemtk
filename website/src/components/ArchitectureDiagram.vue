<script setup>
import ArchitectureMap from './ArchitectureMap.vue'
import MessageBusDiagram from './MessageBusDiagram.vue'
</script>

<template>
  <section class="arch" id="architecture">
    <div class="container">
      <header class="arch-head">
        <div class="head-meta">
          <span class="tag-line">{{ $t('架构模块') }}</span>
          <span class="head-counter">
            <span class="counter-num">05</span>
            <span class="counter-label">{{ $t('层后端职责') }}</span>
          </span>
        </div>
        <h2 class="arch-title">
          <span>{{ $t('从接入到投递，') }}</span>
          <span class="ink-mark">{{ $t('以消息总线为核心') }}</span>
        </h2>
        <p class="arch-subtitle">{{ $t('连接渠道接入、运营工作台、后端服务与数据存储，清晰呈现每一层的职责。') }}</p>
      </header>

      <ArchitectureMap />
      <header class="bus-heading"><span class="tag-line">{{ $t('消息总线') }}</span><h2 class="arch-title">{{ $t('消息总线数据流向图') }}</h2><p class="arch-subtitle">{{ $t('从多渠道入站到统一消息存储，再到回复领取与投递回执。') }}</p></header>
      <MessageBusDiagram />
    </div>
  </section>
</template>

<style scoped>
.arch { padding: 96px 0; background: var(--bg); }
.arch-head { margin-bottom: 36px; }
.head-meta { display: flex; align-items: center; gap: 12px; margin-bottom: 14px; }
.tag-line { font-size: 0.76rem; font-weight: 700; letter-spacing: 0.08em; text-transform: uppercase; color: var(--primary); }
.head-counter { display: inline-flex; align-items: baseline; gap: 6px; color: var(--muted); font-size: 0.78rem; }
.counter-num { font-family: var(--font-mono); font-size: 1rem; color: var(--text); font-weight: 700; }
.arch-title { font-family: var(--font-display); font-size: clamp(1.8rem, 4vw, 3rem); line-height: 1.2; margin-bottom: 12px; }
.ink-mark { color: var(--primary); }
.arch-subtitle { color: var(--text-secondary); line-height: 1.8; max-width: 760px; }
.bus-heading { margin-top: 72px; }
</style>
