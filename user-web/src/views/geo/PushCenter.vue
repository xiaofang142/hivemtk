<template>
  <div class="push-center">
    <el-alert
      v-if="quotaError"
      title="配额读取失败，请重试"
      type="error"
      :closable="false"
    />
    <p v-else-if="!loading && !Object.keys(quota).length">
      暂无可用平台，请先检查推送配置。
    </p>
    <el-row :gutter="16">
      <el-col
        v-for="(status, plat) in quota"
        :key="plat"
        :span="8"
      >
        <el-card
          shadow="hover"
          class="quota-card"
        >
          <div class="plat-name">
            {{ plat }}
          </div>
          <el-progress
            v-if="status.remain >= 0 && status.used + status.remain > 0"
            :percentage="Math.round(100 * status.used / (status.used + status.remain))"
          />
          <div class="plat-detail">
            已用 {{ status.used }} ·
            <span v-if="status.remain >= 0">剩余 {{ status.remain }}</span>
            <span v-else>∞ 无限额</span>
          </div>
        </el-card>
      </el-col>
    </el-row>
    <el-button
      :loading="loading"
      :disabled="pushing"
      @click="loadQuota"
    >
      刷新配额
    </el-button>

    <el-card
      shadow="never"
      style="margin-top:16px"
    >
      <template #header>
        <div class="card-header">
          <span>手动推送</span>
        </div>
      </template>
      <el-input
        v-model="urlsText"
        :disabled="pushing"
        type="textarea"
        :rows="4"
        placeholder="每行一个 URL，粘贴要推送的文章地址"
      />
      <div style="margin-top:8px">
        <el-checkbox-group
          v-model="selectedPlatforms"
          :disabled="pushing || loading"
        >
          <el-checkbox
            v-for="(status, platform) in quota"
            :key="platform"
            :value="platform"
            :disabled="status.remain === 0"
          >
            {{ platformNames[platform] }}
          </el-checkbox>
        </el-checkbox-group>
        <el-button
          type="primary"
          :loading="pushing"
          :disabled="loading || !selectedPlatforms.length || !urlsText.trim()"
          style="margin-left:12px"
          @click="push"
        >
          推送
        </el-button>
      </div>
    </el-card>
    <section
      v-if="results.length"
      class="push-results"
      aria-live="polite"
    >
      <h3>本批推送结果</h3>
      <p>平台受理后仍需等待收录。结果待核实时，请先到对应平台核对。</p>
      <el-alert
        v-if="batchWarning"
        title="推送或记录保存未全部确认，请核对回执。"
        type="warning"
        :closable="false"
      />
      <ul>
        <li
          v-for="result in results"
          :key="result.key"
        >
          {{ result.platform }} · {{ result.url }} · {{ result.status }}
          <el-button
            v-if="result.status === '失败'"
            :disabled="pushing || loading || !hasQuota(result.platform, 1)"
            @click="submitBatch([result.url], [result.platform], result)"
          >
            重试此项
          </el-button>
        </li>
      </ul>
    </section>
  </div>
</template>

<script setup>
import { ref, onMounted } from 'vue'
import { geoApi } from '@/api/geo'
import { ElMessage } from 'element-plus'
const platformNames = { baidu: '百度', google: 'Google', indexnow: 'IndexNow' }
const quota = ref({})
const loading = ref(false)
const quotaError = ref(false)
const pushing = ref(false)
const batchWarning = ref(false)
const results = ref([])
const urlsText = ref('')
const selectedPlatforms = ref([])

async function loadQuota() {
  if (loading.value) return
  loading.value = true
  quotaError.value = false
  try {
    const response = await geoApi.getPushQuota()
    if (!response || typeof response !== 'object' || Array.isArray(response) || 'error' in response) throw new Error()
    const registered = {}
    for (const platform of Object.keys(platformNames)) {
      const status = response[platform]
      if (status?.registered !== true) continue
      if (!Number.isSafeInteger(status.used) || status.used < 0 || !Number.isSafeInteger(status.remain) || status.remain < -1) throw new Error()
      registered[platform] = status
    }
    quota.value = registered
  } catch {
    quota.value = {}
    quotaError.value = true
  } finally {
    selectedPlatforms.value = selectedPlatforms.value.filter(platform => hasQuota(platform, 1))
    loading.value = false
  }
}

function hasQuota(platform, count) {
  const remaining = quota.value[platform]?.remain
  return remaining === -1 || remaining >= count
}

function push() {
  const urls = [...new Set(urlsText.value.split('\n').map(line => line.trim()).filter(Boolean))]
  if (!urls.length || urls.length > 2000) return ElMessage.warning('每次请提交 1 到 2000 个不同的 URL')
  if (urls.some(url => !/^https?:\/\//i.test(url) || /\s/.test(url) || !URL.canParse(url))) {
    return ElMessage.warning('每行请输入一个完整的 HTTP 或 HTTPS 地址')
  }
  return submitBatch(urls, [...selectedPlatforms.value])
}

function readResults(urls, platforms, records) {
  const outcomes = new Map()
  for (const record of Array.isArray(records) ? records : []) {
    const key = JSON.stringify([record?.platform, record?.url])
    let status = '结果待核实'
    if (!outcomes.has(key)) {
      if (record?.success_count === 1 && record.fail_count === 0) status = '已受理'
      if (record?.fail_count === 1 && record.success_count === 0) status = '失败'
    }
    outcomes.set(key, status)
  }
  return platforms.flatMap(platform => {
    const rows = urls.map(url => {
      const key = JSON.stringify([platform, url])
      return { key, platform, url, status: outcomes.get(key) || '结果待核实' }
    })
    if (platform === 'baidu' && rows.some(row => row.status !== rows[0].status)) {
      for (const row of rows) row.status = '结果待核实'
    }
    return rows
  })
}

async function submitBatch(urls, platforms, retry) {
  if (pushing.value || loading.value || !platforms.length) return
  if (platforms.some(platform => !hasQuota(platform, urls.length))) return ElMessage.warning('所选平台可用配额不足')
  pushing.value = true
  if (!retry) {
    results.value = []
    batchWarning.value = false
  }
  let records
  try {
    const response = await geoApi.pushUrls({ urls, platforms })
    records = response?.records
  } catch (error) {
    batchWarning.value = true
    records = error.response?.data?.data?.records
  } finally {
    const outcomes = readResults(urls, platforms, records)
    if (retry) {
      retry.status = outcomes[0].status
    } else {
      results.value = outcomes
      urlsText.value = ''
      selectedPlatforms.value = []
    }
    await loadQuota()
    pushing.value = false
  }
}
onMounted(loadQuota)
</script>

<style scoped>
.quota-card { text-align:center; }
.plat-name { font-size:16px; font-weight:bold; margin-bottom:8px; }
.plat-detail { margin-top:8px; font-size:12px; color:#666; }
.push-results li { margin: 8px 0; overflow-wrap: anywhere; }
</style>
