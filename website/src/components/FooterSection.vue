<script setup>
import { useSiteContact } from '../composables/useSiteContact.js'
import { footer } from '../config/content.js'

const { wechatId, wechatQrURL, email, phone, serviceHours } = useSiteContact()
</script>

<template>
  <footer>
    <div class="container">
      <div class="directory">
        <div v-for="group in footer.groups" :key="group.title" class="links">
          <strong>{{ $t(group.title) }}</strong>
          <a v-for="link in group.links" :key="link.href" :href="link.href">{{ $t(link.label) }}</a>
        </div>
        <div class="contact">
          <img v-if="wechatQrURL" :src="wechatQrURL" :alt="$t('微信二维码')" width="100" height="100" loading="lazy" />
          <div>
            <strong>{{ $t('联系') }}</strong>
            <p v-if="wechatId">{{ $t('微信') }} <bdi>{{ wechatId }}</bdi></p>
            <a v-if="email" :href="`mailto:${email}`">{{ email }}</a>
            <a v-if="phone" :href="`tel:${phone}`">{{ phone }}</a>
            <p v-if="serviceHours">{{ $t(serviceHours) }}</p>
          </div>
        </div>
      </div>
      <div class="credits">
        <span dir="ltr">{{ footer.copyright }}</span>
        <a v-for="link in footer.externalLinks" :key="link.href" :href="link.href" target="_blank" rel="noopener noreferrer">{{ link.label }}</a>
      </div>
    </div>
  </footer>
</template>

<style scoped>
footer { background: var(--bg-subtle); color: var(--text-soft); font-size: .9rem; padding: 34px 0; }
.directory { display: grid; grid-template-columns: 1fr auto; align-items: center; gap: 10px 42px; }
.links, .credits { display: flex; flex-wrap: wrap; gap: 4px 25px; align-items: center; }
strong { color: var(--text); }
a { display: block; padding-block: 6px; }
a:hover { color: var(--primary); text-decoration: underline; }
.contact { grid-area: 1 / 2 / 3 / 3; display: flex; align-items: center; gap: 20px; line-height: 2; overflow-wrap: anywhere; }
img { border-radius: 12px; }
.credits { border-top: 1px solid var(--border); margin-top: 26px; padding-top: 16px; padding-inline-end: 64px; color: var(--text-muted); font-size: .83rem; }
.credits span { margin-inline-end: auto; }
@media (max-width: 960px) {
  .directory { grid-template-columns: repeat(2, minmax(0, 1fr)); align-items: start; gap: 22px; }
  .links { flex-direction: column; align-items: start; }
  .contact { grid-area: auto / 1 / auto / -1; }
  .credits { padding-inline-end: 0; gap: 6px 18px; }
  .credits span { width: 100%; }
}
</style>
