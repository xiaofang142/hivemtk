<template>
  <div class="p-4">
    <el-card>
      <template #header>
        <div class="flex items-center justify-between">
          <span>桥接扩展安装包</span>
          <el-button
            size="small"
            :loading="loading"
            @click="load"
          >
            刷新
          </el-button>
        </div>
      </template>

      <el-alert
        type="info"
        :closable="false"
        show-icon
        class="mb-3"
        title="扩展不上架 Chrome Web Store：由平台运营上传安装包，租户在此下载后自行安装。"
      />

      <el-alert
        v-if="error"
        type="warning"
        :closable="false"
        show-icon
        class="mb-3"
        :title="error"
      />

      <template v-if="pkg">
        <el-descriptions
          :column="1"
          border
          class="mb-3"
        >
          <el-descriptions-item label="扩展名称">
            {{ pkg.name || 'HiveBridge 蜂桥' }}
          </el-descriptions-item>
          <el-descriptions-item label="版本">
            {{ pkg.version || '-' }}
          </el-descriptions-item>
          <el-descriptions-item label="文件大小">
            {{ formatSize(pkg.size_bytes) }}
          </el-descriptions-item>
          <el-descriptions-item label="SHA256">
            <span class="font-mono text-xs break-all">{{ pkg.file_sha256 || '-' }}</span>
          </el-descriptions-item>
        </el-descriptions>

        <el-button
          type="primary"
          :loading="downloading"
          @click="download"
        >
          下载安装包
        </el-button>
      </template>

      <el-empty
        v-else-if="!loading && !error"
        description="暂无安装包信息"
      />
    </el-card>

    <el-card class="mt-4">
      <template #header>
        <span>安装步骤</span>
      </template>
      <ol class="text-sm leading-7 text-gray-600 pl-4">
        <li>下载上方安装包（.zip），解压到任意目录（解压后根目录应直接是 manifest.json）。</li>
        <li>打开 Chrome，地址栏输入 <code>chrome://extensions</code>。</li>
        <li>右上角开启「开发者模式」。</li>
        <li>点「加载已解压的扩展程序」，选择刚才解压出来的目录。</li>
        <li v-if="tenantMode === true">
          点扩展图标，在「服务端地址」填下方任一地址（默认已预填线上，点「线上/本地」可切换），填入「桥接凭证」与租户短码后保存。
        </li>
        <li v-else>
          点扩展图标，把「服务端地址」改成下方「本部署地址」（安装包默认预填的是云端地址，私域部署必须覆盖成这一个），再填入「桥接凭证」后保存。
        </li>
      </ol>
      <div class="mt-2 text-sm text-gray-600">
        <div class="mb-1 font-medium">
          服务端地址（点「复制」后粘贴进扩展）：
        </div>
        <div class="flex flex-wrap items-center gap-x-4 gap-y-1">
          <span
            v-for="item in serverUrls"
            :key="item.url"
          >
            {{ item.label }}：<code class="font-mono text-xs">{{ item.url }}</code>
            <el-button
              size="small"
              link
              type="primary"
              @click="copyServerUrl(item.url)"
            >
              复制
            </el-button>
          </span>
        </div>
        <div class="mt-1 text-xs text-gray-400">
          {{ addressFootnote }}
        </div>
      </div>
      <el-alert
        v-if="tenantMode === true"
        type="warning"
        :closable="false"
        show-icon
        title="租户短码必填"
        description="SaaS 多租户部署下，服务端靠租户短码（或账号行自证）确定私信归属；首次上报缺短码会被拒绝。"
      />
    </el-card>
  </div>
</template>

<script setup>
import { computed, onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { getBridgeExtensionPackage } from '@/api/bridgeExtension.js'
import { DEFAULT_LOCAL_USER_SERVER_URL, DEFAULT_USER_SERVER_PORT } from '@/constants/userServerEndpoints.js'
import { getBootstrap } from '@/utils/bootstrapState.js'
import { http } from '@/utils/request'

const INJECTED_ONLINE_URL = (import.meta.env && import.meta.env.VITE_BRIDGE_ONLINE_SERVER) || ''
const ONLINE_SERVER_URL =
  INJECTED_ONLINE_URL || (typeof window !== 'undefined' ? window.location.origin : '')
const LOCAL_SERVER_URL = DEFAULT_LOCAL_USER_SERVER_URL
const DEPLOY_ORIGIN = (typeof window !== 'undefined' && window.location?.origin) || ''

const copyServerUrl = async (url) => {
  try {
    await navigator.clipboard.writeText(url)
    ElMessage.success('已复制：' + url)
  } catch {
    const ta = document.createElement('textarea')
    ta.value = url
    document.body.appendChild(ta)
    ta.select()
    document.execCommand('copy')
    document.body.removeChild(ta)
    ElMessage.success('已复制：' + url)
  }
}

const pkg = ref(null)
const loading = ref(false)
const downloading = ref(false)
const error = ref('')

const boot = getBootstrap()
const tenantMode = ref(boot.resolved ? !!boot.tenantMode : null)
if (tenantMode.value === null) {
  http.get('/api/public/config', undefined, { _silent: true })
    .then((res) => {
      const cfg = res?.data ?? res
      tenantMode.value = !!cfg?.tenant_mode
    })
    .catch(() => { tenantMode.value = false })
}

const serverUrls = computed(() => {
  const local = { label: '本地', url: LOCAL_SERVER_URL }
  if (tenantMode.value === true && ONLINE_SERVER_URL) {
    return [{ label: '线上（默认）', url: ONLINE_SERVER_URL }, local]
  }
  const items = []
  if (DEPLOY_ORIGIN) items.push({ label: '本部署地址（默认）', url: DEPLOY_ORIGIN })
  items.push(local)
  return items
})

const addressFootnote = computed(() => {
  if (tenantMode.value === true && ONLINE_SERVER_URL) {
    return `线上是云端 SaaS 的 user-server（从本页下载安装包的租户直接用它）；本地是本机自部署 user-server（默认端口 ${DEFAULT_USER_SERVER_PORT}）。扩展弹窗里「线上 / 本地」两个按钮可一键填入。`
  }
  if (tenantMode.value === true) {
    return `本部署地址就是当前访问的这个服务器；本地是本机自部署 user-server（默认端口 ${DEFAULT_USER_SERVER_PORT}）。本次构建未注入云端地址，故不展示线上入口。`
  }
  return `本部署地址就是当前访问的这个服务器（私域独立部署请用它，不要填云端地址）；本地是本机同机自部署 user-server（默认端口 ${DEFAULT_USER_SERVER_PORT}）。`
})

const load = async () => {
  loading.value = true
  error.value = ''
  try {
    pkg.value = await getBridgeExtensionPackage() || null
    if (!pkg.value) error.value = '当前部署未接入平台，或平台尚未上架桥接扩展包'
  } catch (e) {
    pkg.value = null
    error.value = (e && (e.message || e.msg)) || '获取安装包信息失败'
  } finally {
    loading.value = false
  }
}

const download = async () => {
  if (!pkg.value || !pkg.value.download_url) return
  downloading.value = true
  try {
    const a = document.createElement('a')
    a.href = pkg.value.download_url
    a.download = pkg.value.filename || 'hivemtk-bridge.zip'
    a.rel = 'noopener'
    document.body.appendChild(a)
    a.click()
    document.body.removeChild(a)
    ElMessage.success('已开始下载，下载后解压安装')
  } catch (e) {
    ElMessage.error('下载失败：' + ((e && e.message) || e))
  } finally {
    downloading.value = false
  }
}

const formatSize = (bytes) => {
  const n = Number(bytes)
  if (!Number.isFinite(n) || n <= 0) return '-'
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`
  return `${(n / 1024 / 1024).toFixed(2)} MB`
}

onMounted(load)
</script>
