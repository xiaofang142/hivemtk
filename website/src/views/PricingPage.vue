<script setup>
import PageHeader from '../components/PageHeader.vue'
import { hero, pricingPage as page } from '../config/content.js'
</script>

<template>
  <div>
    <PageHeader
      :kicker="page.kicker"
      :title="page.title"
      :gradient-index="page.gradientIndex"
      :subtitle="page.subtitle"
      :breadcrumbs="[{ label: '首页', href: '/' }, { label: '按需订阅' }]"
    />

    <div class="container">
      <div class="pricing-cloud-cta">
        <p>{{ $t(page.subtitle) }}</p>
        <a :href="hero.cloudCta.href" target="_blank" rel="noopener noreferrer" class="btn btn-primary">
          {{ $t(hero.cloudCta.text) }}
        </a>
      </div>
    </div>

    <section class="pricing-plans">
      <div class="container plan-grid">
        <article v-for="(plan, index) in page.plans" :key="plan.name" class="plan-card" :class="{ 'plan-card-featured': plan.featured }">
          <div class="plan-topline">
            <span class="plan-index">{{ String(index + 1).padStart(2, '0') }}</span>
          </div>
          <h2 class="plan-name">{{ $t(plan.name) }}</h2>
          <div class="plan-price">{{ plan.price }}</div>
          <div class="plan-cycle">{{ $t(plan.cycle) }}</div>
          <p class="plan-description">{{ $t(plan.desc) }}</p>
          <ul class="plan-items">
            <li v-for="item in plan.items" :key="item">{{ $t(item) }}</li>
          </ul>
          <router-link :to="plan.href" class="plan-link">{{ $t(plan.cta) }}</router-link>
        </article>
      </div>
    </section>

    <section class="pricing-faq">
      <div class="container narrow-container">
        <h2 class="section-title">{{ $t(page.faqTitle) }}</h2>
        <div class="faq-list">
          <details v-for="faq in page.faqs" :key="faq.q" class="faq-item">
            <summary>{{ $t(faq.q) }}</summary>
            <p>{{ $t(faq.a) }}</p>
          </details>
        </div>
      </div>
    </section>
  </div>
</template>

<style scoped>
.pricing-plans,
.pricing-faq {
  padding: 72px 0;
}
.pricing-cloud-cta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 24px;
  margin-top: 28px;
  padding: 20px 24px;
  border: 1px solid var(--primary-border);
  border-radius: var(--radius-lg);
  background: var(--primary-soft);
  color: var(--text-soft);
}
.pricing-faq {
  background: var(--bg-subtle);
  border-top: 1px solid var(--border);
}
.plan-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 280px), 1fr));
  gap: 20px;
}
.plan-card {
  display: flex;
  flex-direction: column;
  padding: 28px;
  background: var(--bg-surface);
  border: 1px solid var(--border);
  border-radius: 14px;
}
.plan-card-featured {
  border-color: var(--primary);
  box-shadow: 0 10px 30px var(--primary-soft);
}
.plan-topline {
  display: flex;
  align-items: center;
  justify-content: space-between;
  min-height: 28px;
}
.plan-index {
  color: var(--primary);
  font-family: var(--font-mono);
  font-size: 0.8rem;
  font-weight: 700;
}
.plan-name {
  margin: 24px 0 8px;
  color: var(--text);
  font-family: var(--font-display);
  font-size: 1.35rem;
}
.plan-price {
  color: var(--text);
  font-family: var(--font-display);
  font-size: 2rem;
  font-weight: 800;
}
.plan-cycle {
  margin-top: 2px;
  color: var(--text-muted);
  font-size: 0.82rem;
}
.plan-description {
  min-height: 54px;
  margin: 20px 0;
  color: var(--text-soft);
  line-height: 1.7;
}
.plan-items {
  display: grid;
  gap: 8px;
  margin: 0 0 24px;
  padding: 0;
  color: var(--text-soft);
  list-style: none;
  line-height: 1.6;
}
.plan-items li {
  padding-inline-start: 18px;
  position: relative;
}
.plan-items li::before {
  position: absolute;
  inset-inline-start: 0;
  color: var(--primary);
  content: '•';
}
.plan-link {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-height: 42px;
  margin-top: auto;
  padding: 0 18px;
  border: 1px solid var(--border);
  border-radius: 8px;
  color: var(--text);
  font-weight: 700;
  text-decoration: none;
}
.plan-card-featured .plan-link {
  border-color: var(--primary);
  color: var(--text-inv);
  background: var(--primary);
}
.narrow-container {
  max-width: 820px;
}
.section-title {
  margin: 0 0 24px;
  color: var(--text);
  font-family: var(--font-display);
  font-size: clamp(1.6rem, 3vw, 2.4rem);
}
.faq-list {
  display: grid;
  gap: 12px;
}
.faq-item {
  padding: 18px 20px;
  border: 1px solid var(--border);
  border-radius: 12px;
  background: var(--bg-surface);
}
.faq-item summary {
  color: var(--text);
  cursor: pointer;
  font-weight: 700;
}
.faq-item p {
  margin: 14px 0 0;
  color: var(--text-soft);
  line-height: 1.7;
}
@media (max-width: 640px) {
  .pricing-plans,
  .pricing-faq {
    padding: 48px 0;
  }
  .plan-card {
    padding: 22px;
  }
  .pricing-cloud-cta {
    align-items: flex-start;
    flex-direction: column;
  }
}
</style>
