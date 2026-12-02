<script setup>
import { referenceTopics, reviewedAt } from '../config/technicalReference.js'
</script>

<template>
  <section class="reference-overview" aria-labelledby="reference-overview-title">
    <div class="container">
      <h2 id="reference-overview-title">{{ $t('六个入口，核对系统如何工作') }}</h2>
      <p>{{ $t('从组件与模块到消息字段和失败恢复，按当前源码展开技术细节。') }}</p>
      <ol>
        <li v-for="topic in referenceTopics" :key="topic.id">
          <router-link :to="'/docs#' + topic.id">
            <span class="topic-title">{{ $t(topic.title) }}</span>
            <span class="topic-description">{{ $t(topic.description) }}</span>
            <span aria-hidden="true">→</span>
          </router-link>
        </li>
      </ol>
      <p class="reviewed-at">{{ $t('源码核对日期') }} <time :datetime="reviewedAt">{{ reviewedAt }}</time></p>
    </div>
  </section>
</template>

<style scoped>
.reference-overview { padding-block: 72px; border-block: 1px solid var(--border); }
h2 { font-family: var(--font-display); font-size: clamp(1.6rem, 3vw, 2.4rem); margin-block: 0 12px; }
p { color: var(--text-secondary); line-height: 1.8; }
ol { padding-inline-start: 26px; margin-block: 28px; }
li { border-bottom: 1px solid var(--border); padding-inline-start: 10px; }
li::marker { color: var(--primary); font-family: var(--font-mono); }
a { display: grid; grid-template-columns: minmax(150px, 0.35fr) 1fr auto; align-items: baseline; gap: 20px; padding-block: 20px; color: var(--text); text-decoration: none; }
a:hover .topic-title { color: var(--primary); text-decoration: underline; text-underline-offset: 4px; }
a:focus-visible { outline: 2px solid var(--primary); outline-offset: 4px; }
.topic-title { font-size: 1.1rem; font-weight: 600; }
.topic-description { color: var(--text-secondary); line-height: 1.75; }
.reviewed-at { font-size: 0.85rem; color: var(--muted); }
@media (max-width: 640px) {
  .reference-overview { padding-block: 48px; }
  a { grid-template-columns: 1fr auto; gap: 8px; }
  .topic-description { grid-column: 1; grid-row: 2; }
  a > :last-child { grid-column: 2; grid-row: 1; }
}
</style>
