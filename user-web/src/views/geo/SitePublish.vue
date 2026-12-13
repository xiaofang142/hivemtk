<template>
  <div class="site-publish">
    <el-card shadow="never">
      <template #header>
        <div class="card-header">
          <span>📤 {{ $t('menu.geoSitePublish') }}</span>
        </div>
      </template>
      <el-steps
        simple
        style="margin-bottom:24px"
      >
        <el-step
          :title="t('geoSitePublish.exportStep')"
          :status="result?.exported > 0 ? 'success' : 'wait'"
        />
        <el-step
          :title="result?.siteUrl ? t('geoSitePublish.accepted') : t('geoSitePublish.deployStep')"
          :status="result?.siteUrl ? 'process' : 'wait'"
        />
      </el-steps>

      <el-button-group style="margin-bottom:16px">
        <el-button
          :disabled="!!pendingAction"
          :loading="pendingAction === 'export'"
          @click="submit('export')"
        >
          {{ t('geoSitePublish.exportOnly') }}
        </el-button>
        <el-button
          :disabled="!!pendingAction"
          :loading="pendingAction === 'deploy'"
          @click="submit('deploy')"
        >
          {{ t('geoSitePublish.deployOnly') }}
        </el-button>
        <el-button
          type="primary"
          :disabled="!!pendingAction"
          :loading="pendingAction === 'pipeline'"
          @click="submit('pipeline')"
        >
          🚀 {{ t('geoSitePublish.exportAndDeploy') }}
        </el-button>
      </el-button-group>

      <el-alert
        v-if="result"
        :title="feedback.title"
        :type="feedback.type"
        :description="result.siteUrl ? t('geoSitePublish.unconfirmed') : ''"
        show-icon
        :closable="false"
      />
    </el-card>
  </div>
</template>

<script setup>
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { geoApi } from '@/api/geo'
import { isUserReportedError } from '@/utils/errorReporting'
import { ElMessage } from 'element-plus'

const { t } = useI18n({ useScope: 'global' })

const requests = { export: geoApi.exportSite, deploy: geoApi.deploySite, pipeline: geoApi.siteFullPipeline }
const pendingAction = ref('')
const result = ref(null)
const feedback = computed(() => {
  const { action, exported, siteUrl } = result.value
  const messages = []
  if (action !== 'deploy') {
    if (exported === null) messages.push(t('geoSitePublish.exportUnknown'))
    else if (exported === 0) messages.push(t('geoSitePublish.noExports'))
    else messages.push(t('geoSitePublish.exported', { count: exported }))
  }
  if (action !== 'export') messages.push(siteUrl ? `${t('geoSitePublish.accepted')} · ${siteUrl}` : t('geoSitePublish.deployUnknown'))
  const incomplete = (action !== 'deploy' && !exported) || (action !== 'export' && !siteUrl)
  return { title: messages.join(' · '), type: incomplete ? 'warning' : siteUrl ? 'info' : 'success' }
})

function exportCount(value) {
  const count = typeof value === 'string' && /^\d+$/.test(value.trim()) ? Number(value) : value
  return Number.isSafeInteger(count) && count >= 0 ? count : null
}

async function submit(action) {
  if (pendingAction.value) return
  pendingAction.value = action
  result.value = null
  try {
    const response = await requests[action]()
    result.value = {
      action,
      exported: action === 'deploy' ? null : exportCount(response?.exported),
      siteUrl: action !== 'export' && typeof response?.site_url === 'string' ? response.site_url.trim() : ''
    }
    ElMessage[feedback.value.type](feedback.value.title)
  } catch (error) {
    if (action !== 'export' || !isUserReportedError(error)) ElMessage.error(error?.message || t('geoSitePublish.requestFailed'))
  } finally {
    pendingAction.value = ''
  }
}
</script>
