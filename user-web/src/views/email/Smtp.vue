<template>
  <div class="email-settings">
    <div class="toolbar">
      <el-button
        type="primary"
        :disabled="loading || saving"
        @click="openForm()"
      >
        <el-icon><Plus /></el-icon> {{ t('businessCopy.email.addSender') }}
      </el-button>
    </div>

    <el-alert
      v-if="loadFailed"
      type="error"
      :closable="false"
      :title="t('emailSmtp.loadFailed')"
    >
      <el-button @click="fetchEmailSmtp">
        {{ t('重试') }}
      </el-button>
    </el-alert>
    <el-table
      v-else
      v-loading="loading"
      :data="tableData"
      border
      stripe
      style="width: 100%"
    >
      <el-table-column
        prop="name"
        :label="t('businessCopy.email.senderName')"
        width="300"
      />
      <el-table-column
        prop="server"
        :label="t('服务器地址')"
        width="200"
      />
      <el-table-column
        prop="port"
        :label="t('端口')"
        width="100"
      />
      <el-table-column
        prop="limit"
        :label="t('businessCopy.email.dailyLimit')"
        width="100"
      />
      <el-table-column
        prop="username"
        :label="t('用户名')"
      />
      <el-table-column
        :label="t('操作')"
        width="200"
        align="center"
      >
        <template #default="scope">
          <el-button
            size="small"
            :disabled="loading || saving"
            @click="openForm(scope.row)"
          >
            {{ t('编辑') }}
          </el-button>
          <el-button
            size="small"
            type="danger"
            :disabled="loading || saving"
            @click="handleDelete(scope.row.id)"
          >
            {{ t('删除') }}
          </el-button>
        </template>
      </el-table-column>
    </el-table>

    <el-dialog
      :model-value="!!form"
      :title="editing ? t('businessCopy.email.editSender') : t('businessCopy.email.addSender')"
      width="600px"
      :close-on-click-modal="!saving"
      :close-on-press-escape="!saving"
      :show-close="!saving"
      @update:model-value="form = null"
    >
      <el-form
        v-if="form"
        ref="formRef"
        :model="form"
        :rules="rules"
        :disabled="saving"
        label-width="120px"
        @submit.prevent="submitForm"
      >
        <el-form-item
          :label="t('businessCopy.email.senderName')"
          prop="name"
        >
          <el-input
            v-model="form.name"
            :placeholder="t('businessCopy.email.senderNamePlaceholder')"
          />
        </el-form-item>
        <el-form-item
          :label="t('服务器地址')"
          prop="server"
        >
          <el-input
            v-model="form.server"
            :placeholder="t('emailSmtp.serverPlaceholder')"
          />
        </el-form-item>
        <el-form-item
          :label="t('端口')"
          prop="port"
        >
          <el-input
            v-model="form.port"
            :placeholder="t('请输入端口号')"
            inputmode="numeric"
          />
        </el-form-item>
        <el-form-item
          :label="t('用户名')"
          prop="username"
        >
          <el-input
            v-model="form.username"
            :placeholder="t('请输入用户名')"
          />
        </el-form-item>
        <el-form-item
          :label="t('密码')"
          prop="password"
        >
          <el-input
            v-model="form.password"
            :placeholder="editing ? t('emailSmtp.keepPassword') : t('请输入密码')"
            type="password"
            autocomplete="new-password"
          />
        </el-form-item>
        <el-form-item
          :label="t('businessCopy.email.dailyLimit')"
          prop="limit"
        >
          <el-input
            v-model="form.limit"
            :placeholder="t('businessCopy.email.dailyLimitPlaceholder')"
            inputmode="numeric"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button
          :disabled="saving"
          @click="form = null"
        >
          {{ t('取消') }}
        </el-button>
        <el-button
          type="primary"
          :loading="saving"
          @click="submitForm"
        >
          {{ t('确定') }}
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Plus } from '@element-plus/icons-vue'
import { emailApi } from '@/api/email'
import { isUserReportedError } from '@/utils/errorReporting'

const { t } = useI18n()
const tableData = ref([])
const loading = ref(false)
const loadFailed = ref(false)
const saving = ref(false)
const formRef = ref(null)
const form = ref(null)
const editing = computed(() => !!form.value?.id)

const fetchEmailSmtp = async () => {
  if (loading.value) return
  loading.value = true
  loadFailed.value = false
  try {
    const result = await emailApi.getEmailSmtpList()
    if (!Array.isArray(result?.list) || !result.list.every(row => typeof row?.id === 'string' && row.id.trim())) {
      throw new TypeError('Invalid SMTP account list')
    }
    tableData.value = result.list.map(({ id, name, server, port, username, limit }) => ({
      id, name, server, port, username, limit
    }))
  } catch {
    tableData.value = []
    loadFailed.value = true
  } finally {
    loading.value = false
  }
}

onMounted(fetchEmailSmtp)

const openForm = (row) => {
  if (loading.value || saving.value) return
  form.value = row
    ? { ...row, password: '' }
    : { id: '', name: '', server: '', port: '', username: '', password: '', limit: 50 }
}

const textRule = (message, required = true) => ({
  required,
  trigger: 'blur',
  validator: (_rule, value, callback) => {
    const valid = (!required && value === '') || (typeof value === 'string' && value.trim() !== '')
    callback(valid ? undefined : new Error(message))
  }
})

const integerRule = (max, message) => ({
  required: true,
  trigger: 'blur',
  validator: (_rule, value, callback) => {
    const number = Number(value)
    const valid = /^\d+$/.test(value) && Number.isSafeInteger(number) && number > 0 && number <= max
    callback(valid ? undefined : new Error(message))
  }
})

const rules = computed(() => ({
  name: textRule(t('businessCopy.email.senderNamePlaceholder')),
  server: textRule(t('emailSmtp.serverPlaceholder')),
  port: integerRule(65535, t('emailSmtp.portRange')),
  username: textRule(t('请输入用户名')),
  password: textRule(editing.value ? t('emailSmtp.blankPassword') : t('请输入密码'), !editing.value),
  limit: integerRule(Number.MAX_SAFE_INTEGER, t('emailSmtp.limitRange'))
}))

const handleDelete = async (id) => {
  if (saving.value || loading.value) return
  saving.value = true
  try {
    await ElMessageBox.confirm(t('businessCopy.email.deleteSenderConfirm'), t('警告'), {
      confirmButtonText: t('确定'),
      cancelButtonText: t('取消'),
      type: 'warning'
    })
    await emailApi.deleteEmailSmtp(id)
    ElMessage.success(t('删除成功'))
    await fetchEmailSmtp()
  } catch (error) {
    if (!isUserReportedError(error)) ElMessage.error(t('删除账号失败'))
  } finally {
    saving.value = false
  }
}

const submitForm = async () => {
  if (saving.value || !formRef.value) return
  saving.value = true
  try {
    const valid = await formRef.value.validate().catch(() => false)
    if (!valid) return
    const { id, name, server, port, username, password, limit } = form.value
    const account = {
      name: name.trim(),
      server: server.trim(),
      port: Number(port),
      username: username.trim(),
      limit: Number(limit)
    }
    if (password !== '') account.password = password
    if (id) await emailApi.updateEmailSmtp(id, account)
    else await emailApi.addEmailSmtp(account)
    ElMessage.success(id ? t('更新成功') : t('新增成功'))
    form.value = null
    await fetchEmailSmtp()
  } catch (error) {
    if (!isUserReportedError(error)) ElMessage.error(t('保存失败'))
  } finally {
    saving.value = false
  }
}
</script>

<style scoped>
.toolbar {
  margin-bottom: 16px;
  display: flex;
  justify-content: flex-end;
}

.email-settings {
  padding: 10px;
}
</style>
