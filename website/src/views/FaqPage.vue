<script setup>
import InboxFilm from '../components/InboxFilm.vue'
import { faqSection } from '../config/content.js'
</script>

<template>
  <section class="container questions">
    <h1>{{ $t(faqSection.tag) }}</h1>
    <InboxFilm />
    <div class="answers">
      <details v-for="item in faqSection.faqs" :key="item.q" name="faq">
        <summary>{{ $t(item.q) }}</summary>
        <p>{{ $t(item.a) }}</p>
      </details>
      <a href="/docs">{{ $t('查看技术说明') }} <span aria-hidden="true">→</span></a>
    </div>
  </section>
</template>

<style scoped>
.questions {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  grid-template-rows: auto 1fr;
  align-items: start;
  gap: 24px 7%;
  padding-block: clamp(44px, 6vw, 88px);
}
h1 { font: 800 clamp(2rem, 3.8vw, 3.2rem)/1.2 var(--font-body); }
figure { grid-area: 1 / 2 / 3 / 3; }
details { border-bottom: 1px solid var(--border); overflow-wrap: anywhere; }
summary { display: flex; gap: 15px; align-items: center; justify-content: space-between; padding-block: 17px; cursor: pointer; font-weight: 700; }
summary::-webkit-details-marker { display: none; }
summary::after { content: '+'; font: 500 1.45rem/1 var(--font-body); }
details[open] summary::after { content: '−'; }
summary:hover, details[open] summary { color: var(--primary); }
p { color: var(--text-soft); padding-bottom: 24px; font-size: .94rem; }
a { display: inline-flex; gap: .6em; margin-top: 26px; color: var(--primary); font-weight: 700; }
a:hover { text-decoration: underline; }
a:dir(rtl) span { transform: scaleX(-1); }
@media (max-width: 840px) {
  .questions { grid-template-columns: minmax(0, 1fr); max-width: 630px; padding-block: 30px 55px; }
  figure { grid-area: auto; }
}
</style>
