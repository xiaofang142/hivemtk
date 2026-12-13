<template>
  <div class="page">
    <el-card>
      <template #header>
        <div class="card-header">
          WhatsApp 账号管理
        </div>
      </template>
      <el-alert
        class="provider-alert"
        type="warning"
        :closable="false"
        show-icon
        title="个人版扫码登录已下线"
        :description="$t('setup.onboarding.page.whatsappAccount.summary')"
      >
        <el-button
          v-if="userStore.isAdmin"
          size="small"
          type="primary"
          link
          @click="$router.push('/whatsapp-cloud')"
        >
          前往 WhatsApp Cloud
        </el-button>
      </el-alert>

      <el-table
        v-loading="loading"
        :data="accounts"
        style="width:100%"
      >
        <el-table-column
          prop="name"
          label="名称"
        />
        <el-table-column
          prop="remark"
          label="备注"
        />
        <el-table-column
          label="状态"
          width="110"
        >
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="statusTagType(row.status)"
            >
              {{ statusLabel(row.status) }}
            </el-tag>
          </template>
        </el-table-column>
      </el-table>
    </el-card>
  </div>
</template>

<script setup>
import { ref, watch } from 'vue'
import { useUserStore } from '@/stores/user'
import api from '@/api/whatsapp'
import { ElMessage } from 'element-plus'
import { toList } from '@/utils/list'
import { isUserReportedError } from '@/utils/errorReporting'

const userStore = useUserStore()
const statusLabel = (v) => ({
  pending: '待连接', connected: '已连接', disconnected: '已断开',
  logged_in: '已登录', logged_out: '未登录', qr_required: '待扫码'
}[v] || v || '-')

const statusTagType = (v) => (v === 'connected' || v === 'logged_in' ? 'success'
  : v === 'pending' || v === 'qr_required' ? 'warning' : 'info')


const accounts = ref([])
const loading = ref(false)
watch([() => userStore.userInfo.tenant_id, () => userStore.userInfo.id], async (_, __, onCleanup) => {
  let current = true
  onCleanup(() => { current = false })
  accounts.value = []
  loading.value = true
  try {
    const result = await api.listAccounts()
    if (current) accounts.value = toList(result)
  } catch (error) {
    if (current && !isUserReportedError(error)) ElMessage.error(error?.message || '获取账号列表失败')
  } finally {
    if (current) loading.value = false
  }
}, { immediate: true })
</script>

<style scoped>
.page { padding: 20px; }
.card-header { font-weight: 600; }
.provider-alert { margin-bottom: 16px; }
</style>
