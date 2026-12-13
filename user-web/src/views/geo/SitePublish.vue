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
          :title="t('exportStep')"
          :status="result?.exported > 0 ? 'success' : 'wait'"
        />
        <el-step
          :title="result?.siteUrl ? t('accepted') : t('deployStep')"
          :status="result?.siteUrl ? 'process' : 'wait'"
        />
      </el-steps>

      <el-button-group style="margin-bottom:16px">
        <el-button
          :disabled="!!pendingAction"
          :loading="pendingAction === 'export'"
          @click="submit('export')"
        >
          {{ t('exportOnly') }}
        </el-button>
        <el-button
          :disabled="!!pendingAction"
          :loading="pendingAction === 'deploy'"
          @click="submit('deploy')"
        >
          {{ t('deployOnly') }}
        </el-button>
        <el-button
          type="primary"
          :disabled="!!pendingAction"
          :loading="pendingAction === 'pipeline'"
          @click="submit('pipeline')"
        >
          🚀 {{ t('exportAndDeploy') }}
        </el-button>
      </el-button-group>

      <el-alert
        v-if="result"
        :title="feedback.title"
        :type="feedback.type"
        :description="result.siteUrl ? t('unconfirmed') : ''"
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

const { t } = useI18n({
  useScope: 'local',
  messages: {
    zh: {
      exportStep: () => '导出 Markdown',
      deployStep: () => '触发部署',
      exportOnly: () => '仅导出',
      deployOnly: () => '仅部署',
      exportAndDeploy: () => '导出并触发部署',
      exported: ({ named }) => `已导出 ${named('count')} 篇`,
      noExports: () => '导出 0 篇，请在内容创作页检查文章是否已发布。',
      exportUnknown: () => '导出数量未确认',
      accepted: () => '部署请求已受理',
      deployUnknown: () => '部署请求是否受理尚未确认',
      unconfirmed: () => '站点上线、蜘蛛推送和健康检查结果均未确认。请在托管平台查看部署进度。',
      requestFailed: () => '请求失败，请核对站点状态。'
    },
    en: {
      exportStep: () => 'Export Markdown',
      deployStep: () => 'Trigger deployment',
      exportOnly: () => 'Export only',
      deployOnly: () => 'Deploy only',
      exportAndDeploy: () => 'Export and trigger deployment',
      exported: ({ named }) => `Articles exported: ${named('count')}`,
      noExports: () => '0 articles exported. Check whether the articles are published in Content Creation.',
      exportUnknown: () => 'Export count unconfirmed',
      accepted: () => 'Deployment request accepted',
      deployUnknown: () => 'Deployment request unconfirmed',
      unconfirmed: () => 'Site availability, crawler submission and health checks are unconfirmed. Check deployment progress with your hosting provider.',
      requestFailed: () => 'Request failed. Check the site status.'
    }
  }
})

const requests = { export: geoApi.exportSite, deploy: geoApi.deploySite, pipeline: geoApi.siteFullPipeline }
const pendingAction = ref('')
const result = ref(null)
const feedback = computed(() => {
  const { action, exported, siteUrl } = result.value
  const messages = []
  if (action !== 'deploy') {
    if (exported === null) messages.push(t('exportUnknown'))
    else if (exported === 0) messages.push(t('noExports'))
    else messages.push(t('exported', { count: exported }))
  }
  if (action !== 'export') messages.push(siteUrl ? `${t('accepted')} · ${siteUrl}` : t('deployUnknown'))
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
    if (action !== 'export' || !isUserReportedError(error)) ElMessage.error(error?.message || t('requestFailed'))
  } finally {
    pendingAction.value = ''
  }
}
</script>
