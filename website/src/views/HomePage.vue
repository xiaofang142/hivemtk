<script setup>
import { computed, reactive, shallowRef } from 'vue'
import HeroSection from '../components/HeroSection.vue'
import MessageJourney from '../components/MessageJourney.vue'
import { footer, hero } from '../config/content.js'
import { demoAgents, demoInquiries } from '../config/inboxDemo.js'

const selected = shallowRef(demoInquiries[0])
const enabled = reactive({ reply: true, lead: true, profile: true })
const nextStep = computed(() => {
  if (!enabled.reply) return selected.value.manualReply
  if (!enabled.lead) return selected.value.manualFollowUp
  return selected.value.nextStep
})
</script>

<template>
  <div class="journey">
    <MessageJourney />
    <HeroSection />
    <section id="inbox" aria-labelledby="inbox-title">
      <div class="frame">
        <p class="eyebrow">{{ $t('自行车店 · 模拟收件箱') }}</p>
        <h2 id="inbox-title">{{ $t('只问几点开门，') }}<em>{{ $t('也算线索吗？') }}</em></h2>
        <p class="hint">{{ $t('选一条顾客消息，试着打开或关闭任意智能体。') }}</p>
        <div class="workbench">
          <div class="messages" role="group" :aria-label="$t('选择模拟咨询')">
            <button v-for="inquiry in demoInquiries" :key="inquiry.name" type="button"
              :aria-pressed="selected === inquiry" @click="selected = inquiry">
              <span>{{ $t(inquiry.name) }} <time dir="ltr">{{ inquiry.time }}</time></span>{{ $t(inquiry.message) }}
              <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M3 12h17m-7-7 7 7-7 7" /></svg>
            </button>
          </div>
          <div class="results">
            <div v-for="agent in demoAgents" :key="agent.id" class="agent">
              <h3><svg viewBox="0 0 24 24" aria-hidden="true"><path :d="agent.icon" /></svg>{{ $t(agent.label) }}</h3>
              <button type="button" role="switch" :aria-label="$t(agent.label)" :aria-checked="enabled[agent.id]"
                @click="enabled[agent.id] = !enabled[agent.id]" />
              <p>{{ $t(enabled[agent.id] ? selected[agent.id] : agent.disabled) }}</p>
            </div>
            <div class="handoff" aria-live="polite" aria-atomic="true">
              <strong>{{ $t('店员下一步') }}</strong>
              <p>{{ $t(nextStep) }}</p>
            </div>
          </div>
        </div>
        <p class="note">{{ $t('以上为预设示例。每个渠道账号可独立启用这三个智能体，客户画像在满足条件后更新。') }}</p>
      </div>
    </section>
    <section id="deploy" aria-labelledby="deploy-title">
      <div class="frame">
        <p class="eyebrow">{{ $t('开源 · AGPL-3.0') }}</p>
        <h2 id="deploy-title">{{ $t('把收件箱放在') }}<br><em>{{ $t('自己的服务器上。') }}</em></h2>
        <p class="boundary">{{ $t('消息和客户资料可以保存在自有环境。启用外部模型、第三方渠道、Webhook 或平台连接时，相关数据会按配置发送给对应服务。') }}</p>
        <div class="links">
          <a class="pill primary" :href="hero.deployCta.href">{{ $t('查看部署指南') }}
            <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M5 19 19 5M6 5h13v13" /></svg>
          </a>
          <a :href="footer.externalLinks[0].href">{{ $t('GitHub 源码') }}
            <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M5 19 19 5M6 5h13v13" /></svg>
          </a>
          <a :href="hero.cloudCta.href">{{ $t(hero.cloudCta.text) }}
            <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M5 19 19 5M6 5h13v13" /></svg>
          </a>
        </div>
      </div>
    </section>
  </div>
</template>

<style scoped src="../../concepts/2026-12-customer-next-step/concept.css"></style>
<style scoped>
.journey {
  --ink: #081d1b;
  --paper: #f9f5e9;
  --honey: #ffbf57;
  --serif: 'Songti SC', 'STSong', 'Noto Serif CJK SC', 'Source Han Serif SC', serif;
  font: 16px/1.6 'PingFang SC', 'Microsoft YaHei', system-ui, sans-serif;
  color: var(--paper);
  background: var(--ink);
}
h2, h3 { font-family: inherit; color: inherit; }
#deploy { padding-bottom: clamp(70px, 9vw, 160px); }
.links { flex-wrap: wrap; }
button { text-align: start; }
:lang(ar) :is(h2, em, .eyebrow) { letter-spacing: normal; }
.messages:dir(rtl) svg { right: auto; left: 12px; transform: scaleX(-1); }
.messages:dir(rtl) button { padding-inline: 18px 42px; }
#deploy:dir(rtl)::before { transform: scaleX(-1); }
@media (max-width: 1200px) {
  section { scroll-margin-top: 68px; }
}
</style>
