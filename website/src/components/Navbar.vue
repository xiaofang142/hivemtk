<script setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { brand, nav } from '../config/content.js'
import { LANGS, setStoredLocale, applyDirection } from '../i18n/locale.js'

const { locale } = useI18n()
const route = useRoute()
const currentLanguage = computed(() => LANGS.find(language => language.code === locale.value)?.label)
const header = ref(null)
const openMenu = ref('')

function toggle(menu) {
  openMenu.value = openMenu.value === menu ? '' : menu
}

function changeLocale(code) {
  locale.value = code
  setStoredLocale(code)
  applyDirection(code)
  openMenu.value = ''
}

function closeOutside(event) {
  if (!header.value.contains(event.target)) openMenu.value = ''
}

watch(() => route.fullPath, () => { openMenu.value = '' })
onMounted(() => {
  document.addEventListener('click', closeOutside)
  document.addEventListener('focusin', closeOutside)
})
onUnmounted(() => {
  document.removeEventListener('click', closeOutside)
  document.removeEventListener('focusin', closeOutside)
})
</script>

<template>
  <header ref="header" :class="{ dusk: route.name === 'Home' }" @keydown.esc="openMenu = ''">
    <div class="container navigation">
      <RouterLink to="/" class="brand" @click="openMenu = ''">
        <svg v-if="route.name === 'Home'" width="36" height="36" viewBox="0 0 44 44" fill="#ffbf57" aria-hidden="true">
          <path d="M21 19C19 9 14 3 8 4 1 5 0 14 6 18c4 3 11 2 15 1Zm2 0C25 9 30 3 36 4c7 1 8 10 2 14-4 3-11 2-15 1ZM10 23h24a14 14 0 0 1-1 5H11a14 14 0 0 1-1-5Zm3 8h18c-2 4-6 7-9 9-3-2-7-5-9-9Z" />
          <circle cx="22" cy="9" r="3.1" />
        </svg>
        <svg v-else width="43" height="40" viewBox="0 0 46 42" fill="none" aria-hidden="true">
          <g stroke="currentColor" stroke-width="2.7" stroke-linejoin="round" transform="rotate(-14 23 21)">
            <path d="M18 17C3 2 21-2 23 14C27-3 44 5 28 17" fill="white" />
            <path d="M8 23 2 26l6 2a13 13 0 0 0 12 9h7a12 12 0 1 0 0-24h-7A13 13 0 0 0 8 23Z" fill="var(--honey)" />
            <path d="M23 13q-9 11 0 24h-5q-9-12 0-23Z" fill="currentColor" />
            <circle cx="31" cy="23" r="1.3" fill="currentColor" />
          </g>
        </svg>
        {{ brand.logoText }}
      </RouterLink>
      <nav id="site-links" :class="{ expanded: openMenu === 'links' }" :aria-label="$t('官网导航')">
        <template v-if="route.name === 'Home'">
          <RouterLink to="/#inbox" @click="openMenu = ''">{{ $t('场景体验') }}</RouterLink>
          <RouterLink to="/#message-bus" @click="openMenu = ''">{{ $t('消息总线') }}</RouterLink>
          <RouterLink to="/#deploy" @click="openMenu = ''">{{ $t('私有化部署') }}</RouterLink>
          <RouterLink to="/faq" @click="openMenu = ''">{{ $t('常见问题') }}</RouterLink>
        </template>
        <template v-else>
          <RouterLink v-for="link in nav.links" :key="link.href" :to="link.href" @click="openMenu = ''">{{ $t(link.label) }}</RouterLink>
        </template>
      </nav>
      <div class="nav-actions">
        <div class="language">
          <button type="button" :aria-expanded="openMenu === 'language'" :aria-label="$t('切换语言')" @click="toggle('language')">
            <svg width="19" height="19" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true">
              <circle cx="12" cy="12" r="10" /><ellipse cx="12" cy="12" rx="4" ry="10" /><path d="M2 12h20" />
            </svg>
            <span>{{ currentLanguage }}</span>
          </button>
          <div v-if="openMenu === 'language'" class="options">
            <button v-for="language in LANGS" :key="language.code" type="button" :lang="language.code" :aria-pressed="locale === language.code" @click="changeLocale(language.code)">{{ language.label }}</button>
          </div>
        </div>
        <a class="experience" :href="nav.cta.href">{{ $t(nav.cta.label) }}</a>
        <button class="menu" type="button" :aria-label="$t('官网导航')" aria-controls="site-links" :aria-expanded="openMenu === 'links'" @click="toggle('links')">
          <svg width="24" height="24" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true">
            <path :d="openMenu === 'links' ? 'M5 5l14 14M19 5 5 19' : 'M3 6h18M3 12h18M3 18h18'" />
          </svg>
        </button>
      </div>
    </div>
  </header>
</template>

<style scoped>
header { position: sticky; top: 0; z-index: 100; background: var(--bg-base); border-bottom: 1px solid var(--border); }
.navigation, .brand, nav, .nav-actions, button { display: flex; align-items: center; }
.navigation { height: 80px; justify-content: space-between; gap: 16px; }
.brand { font-size: 1.53rem; font-weight: 800; letter-spacing: -.045em; gap: 5px; }
nav { gap: clamp(16px, 2.25vw, 34px); }
nav, .nav-actions { font-size: .93rem; font-weight: 600; }
nav a, button { color: var(--text-soft); padding-block: 10px; }
nav a:hover, nav .router-link-active, button:hover, button[aria-pressed=true] { color: var(--primary); }
.nav-actions { gap: 20px; }
button { gap: 6px; font: inherit; min-height: 44px; justify-content: center; }
.language { position: relative; }
.options { position: absolute; top: 100%; inset-inline-end: 0; min-width: 150px; border-radius: 15px; padding: 8px; background: var(--bg-surface); border: 1px solid var(--border); box-shadow: var(--shadow-md); }
.options button { width: 100%; border-radius: 9px; }
.options button:hover { background: var(--bg-subtle); }
.experience { padding: 9px 20px; background: var(--text); color: white; border-radius: 99px; }
.experience:hover { background: var(--primary); }
.menu { display: none; }
.dusk {
  --text-soft: #f9f5e9;
  --primary: #ffbf57;
  --bg-surface: #081d1b;
  --bg-base: #081d1b;
  --bg-subtle: #173832;
  color: var(--text-soft);
  background: transparent;
  border: 0;
  position: absolute;
  inset-inline: 0;
}
.dusk .navigation { width: min(87%, 1460px); padding-inline: 0; height: 96px; }
.dusk nav a { color: inherit; text-shadow: 0 1px 7px #081d1b; }
.dusk nav a:hover { color: var(--primary); }
.dusk .experience { background: #081d1b66; border: 1px solid #fff8e780; }
.dusk .experience:hover { background: var(--text-soft); color: #081d1b; }
@media (max-width: 1200px) {
  .dusk { position: sticky; background: var(--bg-base); }
  .dusk .navigation { height: 68px; width: 90%; }
  body:has(.film) .nav-actions { padding-inline-end: 58px; }
  body:has(.film) .language .options { inset-inline-end: -70px; }
  :global(body:has(.film) .mcw-floating-btn[aria-expanded="false"]) {
    top: 12px;
    bottom: auto !important;
    inset-inline-end: 20px !important;
    width: 44px !important;
    height: 44px !important;
    box-shadow: none !important;
  }
  .navigation { height: 68px; }
  nav { display: none; position: absolute; top: 100%; inset-inline: 0; background: var(--bg-base); box-shadow: 0 12px 18px #1720330a; padding: 16px 32px; }
  nav.expanded { display: grid; gap: 2px; }
  .menu { display: flex; width: 36px; }
}
@media (max-width: 620px) {
  .brand { font-size: 1.28rem; gap: 3px; }
  .brand svg { width: 34px; }
  .nav-actions { gap: 8px; font-size: .83rem; }
  .experience { padding: 8px 13px; }
  .language > button { width: 36px; }
  .language span { display: none; }
  .options { inset-inline-end: -40px; }
}
@media (max-width: 480px) { body:has(.film) .experience { display: none; } }
@media (max-width: 380px) { .experience { display: none; } }
@media (max-width: 350px) { .navigation { gap: 3px; } .nav-actions { gap: 2px; } }
</style>
