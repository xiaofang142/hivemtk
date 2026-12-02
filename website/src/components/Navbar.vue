<script setup>
import { ref, watch, onMounted, onUnmounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useSite } from '../composables/useSite.js'
import i18n from '@/i18n'
import { LANGS, setStoredLocale, applyDirection } from '@/i18n/locale.js'

const { nav, brand } = useSite()
const locale = i18n.global.locale
const langOpen = ref(false)
const langMenuRef = ref(null)
const currentLangLabel = ref('')
const route = useRoute()
const router = useRouter()
const scrolled = ref(false)
const mobileOpen = ref(false)
const mobileMenuId = 'mobile-menu'

function changeLocale(code) {
  locale.value = code
  setStoredLocale(code)
  applyDirection(code)
  refreshCurrentLangLabel()
  closeLangMenu()
}

function toggleLangMenu() {
  langOpen.value = !langOpen.value
}

function closeLangMenu() {
  langOpen.value = false
}

function refreshCurrentLangLabel() {
  const cur = LANGS.find((l) => l.code === locale.value)
  currentLangLabel.value = cur ? cur.label : '简体中文'
}

const handleScroll = () => {
  scrolled.value = window.scrollY > 12
}

const handleClickOutside = (e) => {
  if (langMenuRef.value && !langMenuRef.value.contains(e.target)) closeLangMenu()
}

onMounted(() => {
  handleScroll()
  window.addEventListener('scroll', handleScroll, { passive: true })
  document.addEventListener('click', handleClickOutside)
  refreshCurrentLangLabel()
})

onUnmounted(() => {
  window.removeEventListener('scroll', handleScroll)
  document.removeEventListener('click', handleClickOutside)
})

watch(() => route.fullPath, () => {
  mobileOpen.value = false
  closeLangMenu()
})

watch(locale, refreshCurrentLangLabel)

function isActive(href) {
  if (!href) return false
  if (href.startsWith('/#')) return route.path === '/' && route.hash === href.slice(1)
  return route.path === href
}

function navigate(href) {
  mobileOpen.value = false
  if (href.startsWith('/#')) {
    const hash = href.slice(1)
    if (route.path === '/') {
      router.replace({ hash })
      return
    }
    router.push({ path: '/', hash })
    return
  }
  router.push(href)
}
</script>

<template>
  <header class="nav" :class="{ scrolled }">
    <div class="container nav-inner">
      <a class="brand" href="/" @click.prevent="navigate('/')">
        <span class="brand-mark">H</span>
        <span class="brand-name">{{ brand.logoText }}</span>
      </a>

      <nav class="nav-links" aria-label="主导航">
        <a
          v-for="l in nav.links"
          :key="l.href"
          :href="l.href"
          class="nav-link"
          :class="{ active: isActive(l.href) }"
          @click.prevent="navigate(l.href)"
        >{{ l.label }}</a>
      </nav>

      <div class="nav-actions">
        <div class="lang-menu" ref="langMenuRef">
          <button class="lang-btn" type="button" @click="toggleLangMenu" :aria-label="$t('切换语言')">
            {{ currentLangLabel }}
          </button>
          <div v-if="langOpen" class="lang-dropdown">
            <button
              v-for="l in LANGS"
              :key="l.code"
              type="button"
              class="lang-option"
              :class="{ active: locale === l.code }"
              @click="changeLocale(l.code)"
            >{{ l.label }}</button>
          </div>
        </div>
        <a class="btn btn-primary nav-cta" :href="nav.cta.href" @click.prevent="navigate(nav.cta.href)">{{ nav.cta.label }}</a>
        <button class="mobile-toggle" type="button" :aria-expanded="mobileOpen ? 'true' : 'false'" :aria-controls="mobileMenuId" @click="mobileOpen = !mobileOpen">
          <span></span><span></span><span></span>
        </button>
      </div>
    </div>

    <div v-if="mobileOpen" :id="mobileMenuId" class="mobile-menu container">
      <a
        v-for="l in nav.links"
        :key="'m-' + l.href"
        :href="l.href"
        class="mobile-link"
        :class="{ active: isActive(l.href) }"
        @click.prevent="navigate(l.href)"
      >{{ l.label }}</a>
      <a class="btn btn-primary mobile-cta" :href="nav.cta.href" @click.prevent="navigate(nav.cta.href)">{{ nav.cta.label }}</a>
    </div>
  </header>
</template>

<style scoped>
.nav { position: sticky; top: 0; z-index: 100; backdrop-filter: blur(12px); background: rgba(10, 12, 18, 0.72); border-bottom: 1px solid transparent; transition: border-color .2s, background .2s; }
.nav.scrolled { border-bottom-color: var(--border); background: rgba(10, 12, 18, 0.92); }
.nav-inner { height: 64px; display: flex; align-items: center; justify-content: space-between; gap: 20px; }
.brand { display: inline-flex; align-items: center; gap: 10px; text-decoration: none; color: var(--text); font-weight: 700; }
.brand-mark { width: 32px; height: 32px; border-radius: 10px; display: grid; place-items: center; background: var(--primary-soft); color: var(--primary); font-family: var(--font-display); font-weight: 800; }
.brand-name { font-family: var(--font-display); font-size: 1.2rem; letter-spacing: -0.02em; }
.nav-links { display: flex; align-items: center; gap: 18px; }
.nav-link { color: var(--text-secondary); text-decoration: none; font-size: 0.9rem; font-weight: 500; }
.nav-link:hover, .nav-link.active { color: var(--text); }
.nav-actions { display: flex; align-items: center; gap: 10px; }
.lang-menu { position: relative; }
.lang-btn, .mobile-toggle { background: transparent; border: 1px solid var(--border); color: var(--text-secondary); border-radius: 10px; padding: 8px 10px; font: inherit; cursor: pointer; }
.lang-dropdown { position: absolute; right: 0; top: calc(100% + 8px); background: var(--bg-card); border: 1px solid var(--border); border-radius: 12px; padding: 6px; min-width: 140px; box-shadow: var(--shadow); }
.lang-option { width: 100%; text-align: left; padding: 8px 10px; border: 0; background: transparent; color: var(--text-secondary); border-radius: 8px; cursor: pointer; }
.lang-option:hover, .lang-option.active { background: rgba(255,255,255,0.05); color: var(--text); }
.nav-cta { padding: 9px 14px; font-size: 0.88rem; }
.mobile-toggle { display: none; width: 42px; height: 38px; padding: 8px; flex-direction: column; justify-content: center; gap: 4px; }
.mobile-toggle span { display: block; height: 2px; background: currentColor; border-radius: 2px; }
.mobile-menu { display: none; padding: 12px 0 20px; border-top: 1px solid var(--border); }
.mobile-link { display: block; padding: 10px 0; color: var(--text-secondary); text-decoration: none; }
.mobile-link.active, .mobile-link:hover { color: var(--text); }
.mobile-cta { margin-top: 10px; display: inline-flex; }
@media (max-width: 980px) { .nav-links, .nav-cta { display: none; } .mobile-toggle { display: inline-flex; } .mobile-menu { display: block; } }
</style>
