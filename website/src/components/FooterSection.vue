<script setup>
import { useSiteContact } from '../composables/useSiteContact.js'
import { CLOUD_URL } from '../config/content.js'

const { wechatId, wechatQrURL, email, phone, serviceHours } = useSiteContact()

const repoLinks = [
  { label: 'GitHub', full: 'xiaofang142/hivemtk', href: 'https://github.com/xiaofang142/hivemtk', icon: 'github' },
  { label: 'Gitee', full: 'xhpmayun/hivemtk', href: 'https://gitee.com/xhpmayun/hivemtk', icon: 'gitee' },
]

const productLinks = [
  { label: '技术说明', href: '/docs' },
  { label: '功能模块', href: '/modules' },
  { label: '技术架构', href: '/toolchain' },
  { label: '业务流程', href: '/workflow' },
]

const resourceLinks = [
  { label: '在线体验', href: CLOUD_URL },
  { label: '部署指南', href: '/deploy' },
  { label: '核心能力', href: '/features' },
  { label: '常见问题', href: '/faq' },
]

const legalLinks = [
  { label: 'AGPL-3.0', href: 'https://www.gnu.org/licenses/agpl-3.0.html' },
]
</script>

<template>
  <footer class="footer">
    <div class="container footer-inner">
      <div class="footer-brand">
        <div class="brand-name">HiveMTK</div>
        <p class="brand-desc">{{ $t('连接渠道、客户与会话，按需组合企业私域运营能力。') }}</p>
        <div class="repo-links">
          <a v-for="r in repoLinks" :key="r.label" :href="r.href" target="_blank" rel="noopener noreferrer" class="repo-link">
            <span class="repo-label">{{ r.label }}</span>
            <span class="repo-full">{{ r.full }}</span>
          </a>
        </div>
      </div>

      <div class="footer-cols">
        <div class="footer-col">
          <h4>{{ $t('产品') }}</h4>
          <a v-for="l in productLinks" :key="l.href + l.label" :href="l.href">{{ $t(l.label) }}</a>
        </div>
        <div class="footer-col">
          <h4>{{ $t('资源') }}</h4>
          <a v-for="l in resourceLinks" :key="l.href + l.label" :href="l.href">{{ $t(l.label) }}</a>
        </div>
        <div class="footer-col">
          <h4>{{ $t('协议') }}</h4>
          <a v-for="l in legalLinks" :key="l.href" :href="l.href" target="_blank" rel="noopener noreferrer">{{ l.label }}</a>
        </div>
        <div class="footer-col">
          <h4>{{ $t('联系') }}</h4>
          <div v-if="wechatId" class="contact-item"><span class="contact-k">{{ $t('微信') }}</span><span>{{ wechatId }}</span></div>
          <div v-if="email" class="contact-item"><span class="contact-k">{{ $t('邮箱') }}</span><span>{{ email }}</span></div>
          <div v-if="phone" class="contact-item"><span class="contact-k">{{ $t('电话') }}</span><span>{{ phone }}</span></div>
          <div v-if="serviceHours" class="contact-item"><span class="contact-k">{{ $t('时间') }}</span><span>{{ serviceHours }}</span></div>
          <img v-if="wechatQrURL" :src="wechatQrURL" :alt="$t('微信二维码')" class="qr" />
        </div>
      </div>
    </div>
    <div class="container footer-bottom">
      <span>© 2026 HiveMTK. AGPL-3.0.</span>
    </div>
  </footer>
</template>

<style scoped>
.footer { border-top: 1px solid var(--border); background: var(--bg-card); padding: 56px 0 24px; }
.footer-inner { display: grid; grid-template-columns: minmax(240px, 360px) 1fr; gap: 40px; }
.brand-name { font-family: var(--font-display); font-size: 1.8rem; font-weight: 700; color: var(--text); margin-bottom: 10px; }
.brand-desc { color: var(--text-secondary); line-height: 1.8; margin: 0 0 16px; font-size: 0.92rem; }
.repo-links { display: flex; gap: 10px; flex-wrap: wrap; }
.repo-link { display: inline-flex; gap: 8px; align-items: center; padding: 8px 12px; border-radius: 10px; border: 1px solid var(--border); color: var(--text-secondary); text-decoration: none; font-size: 0.84rem; }
.repo-link:hover { color: var(--text); border-color: var(--border-strong, var(--border)); }
.repo-label { color: var(--text); font-weight: 600; }
.footer-cols { display: grid; grid-template-columns: repeat(4, minmax(120px, 1fr)); gap: 24px; }
.footer-col h4 { margin: 0 0 12px; font-size: 0.85rem; color: var(--text); }
.footer-col a, .contact-item { display: block; color: var(--text-secondary); text-decoration: none; font-size: 0.86rem; line-height: 1.8; }
.footer-col a:hover { color: var(--text); }
.contact-k { color: var(--muted); margin-right: 8px; }
.qr { width: 96px; height: 96px; border-radius: 8px; margin-top: 10px; border: 1px solid var(--border); }
.footer-bottom { margin-top: 28px; padding-top: 18px; border-top: 1px solid var(--border); display: flex; justify-content: space-between; gap: 12px; color: var(--muted); font-size: 0.8rem; }
@media (max-width: 960px) { .footer-inner { grid-template-columns: 1fr; } .footer-cols { grid-template-columns: repeat(2, minmax(120px, 1fr)); } }
@media (max-width: 560px) { .footer-cols { grid-template-columns: 1fr; } .footer-bottom { flex-direction: column; } }
</style>
