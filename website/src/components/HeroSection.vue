<script setup>
import { hero } from '../config/content.js'
import InboxFilm from './InboxFilm.vue'
</script>

<template>
  <section id="hero" class="container introduction">
    <div class="pitch">
      <h1>
        {{ $t(hero.title[0]) }}
        <span>{{ $t(hero.title[1]) }}<svg viewBox="0 0 360 22" preserveAspectRatio="none" aria-hidden="true">
          <path fill="var(--honey)" d="M2 16Q154-11 345 9Q371 16 348 19Q189 11 9 22Q0 22 2 16Z" />
        </svg></span>
      </h1>
      <p>{{ $t(hero.description) }}</p>
      <div class="actions">
        <a :href="hero.cloudCta.href" class="try">{{ $t(hero.cloudCta.text) }}
          <svg viewBox="0 0 24 24" width="21" height="21" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M4 12h16m-7-7 7 7-7 7" /></svg>
        </a>
        <a :href="hero.deployCta.href">{{ $t(hero.deployCta.text) }}</a>
      </div>
    </div>
    <InboxFilm />
  </section>
</template>

<style scoped>
.introduction {
  display: grid;
  grid-template-columns: minmax(0, .82fr) minmax(0, 1fr);
  align-items: center;
  gap: 5%;
  min-height: min(80svh, 850px);
  padding-block: clamp(30px, min(6vw, 6svh), 82px);
}
h1 {
  font: 800 clamp(2.8rem, 5.6vw, 4.6rem)/1.22 var(--font-body);
  letter-spacing: -.05em;
  text-wrap: balance;
}
h1:lang(en) { font: 700 clamp(2.4rem, 4.6vw, 3.85rem)/1.1 var(--font-display); }
h1:lang(ja) { font-size: clamp(1.85rem, 3.75vw, 3.1rem); }
h1:lang(ar) { font-size: clamp(2.1rem, 4.1vw, 3.4rem); letter-spacing: normal; }
h1 span { display: block; width: fit-content; position: relative; isolation: isolate; }
h1 svg { position: absolute; width: 101%; height: .32em; bottom: -.06em; left: 0; z-index: -1; }
p { color: var(--text-soft); font-size: clamp(1rem, 1.4vw, 1.2rem); margin-block: 30px 38px; text-wrap: pretty; }
.actions { display: flex; align-items: center; flex-wrap: wrap; gap: 14px; }
.actions a {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 15px;
  border-radius: 99px;
  padding: 12px 25px;
  border: 1px solid var(--border-strong);
  font-weight: 700;
  transition: background .2s;
}
.actions a:hover { background: var(--bg-subtle); }
.actions .try { background: var(--honey); border-color: transparent; }
.actions .try:hover { background: #ffb91f; }
.try:dir(rtl) svg { transform: scaleX(-1); }
@media (max-width: 840px) {
  .introduction { grid-template-columns: 1fr; gap: 24px; max-width: 630px; padding-block: 24px 54px; }
  .pitch { text-align: center; }
  h1 { font-size: clamp(2.3rem, 10vw, 3.4rem); }
  h1:lang(en), h1:lang(ar) { font-size: clamp(1.9rem, 8vw, 3rem); }
  h1:lang(ja) { font-size: clamp(1.58rem, 7.9vw, 2.9rem); }
  h1 span { margin-inline: auto; }
  p { margin: 14px auto 18px; max-width: 38ch; font-size: clamp(.82rem, 4vw, .95rem); text-wrap: balance; }
  .actions { justify-content: center; gap: 10px; }
  .actions a { padding: 10px 14px; font-size: .9rem; gap: 8px; }
  .actions:lang(en) a, .actions:lang(ar) a { padding-inline: 12px; }
}
@media (max-width: 370px) { .try svg { display: none; } }
</style>
