<script setup>
import PageHeader from '../components/PageHeader.vue'
import FeaturesSection from '../components/FeaturesSection.vue'
import { featuresBand } from '../config/content.js'
</script>

<template>
  <div>
    <PageHeader
      kicker="核心能力"
      :title="['模块化能力', '按事实展示']"
      :gradient-index="1"
      subtitle="HiveMTK 用户端按模块组织能力，覆盖消息接入、统一收件箱、知识库、可选 AI、触达与运营模块。具体启用情况以部署配置和模块状态为准。"
      :breadcrumbs="[{ label: '首页', href: '/' }, { label: '核心能力' }]"
    />
    <FeaturesSection hide-header />
    <section class="features-band">
      <div class="container band-inner">
        <div class="band-text">
          <h2 class="band-title">
            <template v-for="(line, i) in featuresBand.title" :key="i">
              <span v-if="i === 1" class="ink-mark">{{ $t(line) }}</span>
              <template v-else>{{ $t(line) }}</template>
              <br v-if="i < featuresBand.title.length - 1" />
            </template>
          </h2>
          <p class="band-desc">{{ $t(featuresBand.desc) }}</p>
        </div>
        <div class="band-actions">
          <router-link :to="featuresBand.ctaArchitecture.href" class="btn btn-ghost">{{ $t(featuresBand.ctaArchitecture.label) }}</router-link>
          <router-link :to="featuresBand.ctaPricing.href" class="btn btn-primary">{{ $t(featuresBand.ctaPricing.label) }}</router-link>
        </div>
      </div>
    </section>
  </div>
</template>

<style scoped>
.features-band { padding: 72px 0; border-top: 1px solid var(--border); }
.band-inner { display: flex; align-items: center; justify-content: space-between; gap: 24px; flex-wrap: wrap; }
.band-title { font-family: var(--font-display); font-size: clamp(1.6rem, 3vw, 2.4rem); line-height: 1.25; margin: 0 0 10px; }
.ink-mark { color: var(--primary); }
.band-desc { color: var(--text-secondary); line-height: 1.8; margin: 0; max-width: 680px; }
.band-actions { display: flex; gap: 12px; flex-wrap: wrap; }
</style>
