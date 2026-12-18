<template>
  <div class="page cross-account-search-page">
    <div class="page-head">
      <h2 class="page-title">
        {{ t('searchTitle') }}
      </h2>
      <span class="page-sub">{{ t('searchInfo') }}</span>
    </div>
    <CRMIndustrySearch standalone />
    <SupplyChainSearchPanel />
  </div>
</template>

<script setup>
import CRMIndustrySearch from '@/views/crm/CRMIndustrySearch.vue'
import SupplyChainSearchPanel from '@/components/SupplyChainSearchPanel.vue'
import { useCRMSearchLocale } from '@/views/crm/crmSearchLocale'

const { t } = useCRMSearchLocale()
</script>

<style scoped>
.page { padding: 16px; }
.page-head { margin-bottom: 16px; }
.page-title { margin: 0 0 4px; font-size: 20px; font-weight: 600; }
.page-sub { color: var(--el-text-color-secondary); font-size: 13px; }
</style>
