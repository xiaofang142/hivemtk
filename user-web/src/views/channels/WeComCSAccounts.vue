<template>
  <div
    class="channel-config-page"
    data-testid="wecomcs-account-page"
  >
    <el-card shadow="never">
      <template #header>
        <div class="page-header">
          <span>{{ t('wecomcs.title') }}</span>
          <div class="header-actions">
            <el-button
              type="primary"
              data-testid="wecomcs-add"
              :disabled="loading"
              @click="openCreate()"
            >
              {{ t('wecomcs.add') }}
            </el-button>
            <el-button
              :loading="loading"
              data-testid="wecomcs-refresh"
              @click="refresh"
            >
              {{ t('wecomcs.refresh') }}
            </el-button>
          </div>
        </div>
      </template>
      <p class="instructions">
        {{ t('wecomcs.guide') }}
      </p>
      <el-alert
        v-if="loadFailed"
        :title="t('wecomcs.loadFailed')"
        type="error"
        :closable="false"
      />
      <el-empty
        v-else-if="!loading && !accounts.length"
        :description="t('wecomcs.empty')"
        :image-size="80"
      />
      <article
        v-for="account in accounts"
        :key="account.id"
        class="service-account"
      >
        <div class="summary">
          <strong>{{ account.account_name }}</strong>
          <el-tag :type="account.status === 1 ? 'success' : 'info'">
            {{ t('wecomcs.status') }} · {{ switchLabel(account.status === 1) }}
          </el-tag>
          <el-tag :type="account.ai_agent_enabled ? 'success' : 'info'">
            {{ t('wecomcs.ai') }} · {{ switchLabel(account.ai_agent_enabled) }}
          </el-tag>
        </div>
        <dl>
          <dt>{{ t('wecomcs.corp_id') }}</dt>
          <dd>{{ account.corp_id }}</dd>
          <dt>{{ t('wecomcs.open_kfid') }}</dt>
          <dd>{{ account.open_kfid }}</dd>
          <dt>{{ t('wecomcs.sync') }}</dt>
          <dd>{{ account.cursor_updated_at ? new Date(account.cursor_updated_at).toLocaleString(locale) : t('wecomcs.never') }}</dd>
          <dt>{{ t('wecomcs.callback') }}</dt>
          <dd><code>{{ account.callback_path || t('wecomcs.missingLink') }}</code></dd>
        </dl>
        <div class="actions">
          <el-button
            :data-testid="`wecomcs-edit-${account.id}`"
            @click="openEdit(account)"
          >
            {{ t('wecomcs.edit') }}
          </el-button>
          <el-button
            type="primary"
            plain
            :disabled="!account.channel_account_id"
            :data-testid="`wecomcs-policy-${account.id}`"
            @click="openPolicy(account.channel_account_id)"
          >
            {{ t('wecomcs.policy') }}
          </el-button>
          <el-button
            type="danger"
            plain
            :loading="removingID === account.id"
            :disabled="removingID !== null"
            :data-testid="`wecomcs-delete-${account.id}`"
            @click="removeAccount(account)"
          >
            {{ t('wecomcs.delete') }}
          </el-button>
        </div>
      </article>
    </el-card>

    <el-dialog
      v-model="editorVisible"
      :title="editing ? t('wecomcs.edit') : t('wecomcs.add')"
      width="min(720px, 94vw)"
      top="6vh"
      :show-close="!saving"
      :close-on-click-modal="!saving"
      :close-on-press-escape="!saving"
      destroy-on-close
      @close="closeEditor"
    >
      <el-form
        v-if="form"
        :model="form"
        :disabled="saving"
        label-position="top"
        @submit.prevent="save"
      >
        <p class="instructions">
          {{ t(editing ? 'wecomcs.rotateHint' : 'wecomcs.createHint') }}
        </p>
        <strong v-if="editing">{{ editing.account_name }}</strong>
        <el-form-item
          v-if="editing"
          :label="t('wecomcs.open_kfid')"
          required
        >
          <el-input
            v-model="form.open_kfid"
            name="open_kfid"
            autocomplete="off"
          />
        </el-form-item>
        <template v-else>
          <el-form-item
            v-for="field in identityFields"
            :key="field"
            :label="t(`wecomcs.${field}`)"
            required
          >
            <el-input
              v-model="form[field]"
              :name="field"
              autocomplete="off"
            />
          </el-form-item>
        </template>
        <el-form-item
          v-for="field in credentialFields"
          :key="field"
          :label="t(`wecomcs.${field}`)"
          :required="!editing"
        >
          <el-input
            v-model="form[field]"
            type="password"
            :name="field"
            autocomplete="new-password"
            show-password
          />
        </el-form-item>
        <div class="summary">
          <el-switch
            v-if="editing"
            v-model="form.status"
            :active-value="1"
            :inactive-value="0"
            :active-text="t('wecomcs.status')"
            data-testid="wecomcs-status"
          />
          <el-switch
            v-model="form.ai_agent_enabled"
            :active-text="t('wecomcs.ai')"
            data-testid="wecomcs-ai"
          />
        </div>
        <p class="instructions">
          {{ t('wecomcs.policyHint') }}
        </p>
      </el-form>
      <template #footer>
        <el-button
          :disabled="saving"
          @click="closeEditor"
        >
          {{ t('wecomcs.cancel') }}
        </el-button>
        <el-button
          type="primary"
          :loading="saving"
          :disabled="loading"
          data-testid="wecomcs-save"
          @click="save"
        >
          {{ t('wecomcs.save') }}
        </el-button>
      </template>
    </el-dialog>

    <ChannelAccountPolicyDialog ref="policyDialog" />
  </div>
</template>

<script setup>
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage, ElMessageBox } from 'element-plus'
import { wecomcsAccountApi } from '@/api/wecomcsAccount'
import ChannelAccountPolicyDialog from './ChannelAccountPolicyDialog.vue'

const { t, locale } = useI18n()
const identityFields = ['account_name', 'corp_id', 'open_kfid']
const credentialFields = ['secret', 'callback_token', 'encoding_aes_key']
const accounts = ref([])
const loading = ref(false)
const loadFailed = ref(false)
const saving = ref(false)
const removingID = ref(null)
const editing = ref(null)
const editorVisible = ref(false)
const form = ref(null)
const policyDialog = ref(null)
let refreshRevision = 0

function switchLabel(enabled) {
  return t(enabled ? 'wecomcs.enabled' : 'wecomcs.disabled')
}

async function refresh() {
  const revision = ++refreshRevision
  loading.value = true
  loadFailed.value = false
  accounts.value = []
  try {
    const list = await wecomcsAccountApi.list()
    if (revision !== refreshRevision) return
    if (!Array.isArray(list)) throw new Error(t('wecomcs.loadFailed'))
    accounts.value = list
  } catch {
    if (revision === refreshRevision) loadFailed.value = true
  } finally {
    if (revision === refreshRevision) loading.value = false
  }
}

function openCreate(name = '') {
  editing.value = null
  form.value = {
    account_name: name, corp_id: '', open_kfid: '', ai_agent_enabled: false,
    secret: '', callback_token: '', encoding_aes_key: ''
  }
  editorVisible.value = true
}

function openEdit(account) {
  editing.value = account
  form.value = {
    status: account.status, ai_agent_enabled: account.ai_agent_enabled, open_kfid: account.open_kfid || '',
    secret: '', callback_token: '', encoding_aes_key: ''
  }
  editorVisible.value = true
}

function closeEditor() {
  if (saving.value) return
  editorVisible.value = false
  form.value = null
}

function openPolicy(channelAccountID) {
  policyDialog.value?.open(channelAccountID, {
    policyTitle: t('wecomcs.policy'),
    policyHint: t('wecomcs.policyHint'),
    supportsGroup: false,
    platform: 'wecomcs'
  })
}

async function removeAccount(account) {
  if (removingID.value !== null) return
  try {
    await ElMessageBox.confirm(
      t('wecomcs.confirmDelete', { name: account.account_name || `#${account.id}` }),
      t('wecomcs.delete'),
      { type: 'warning' }
    )
  } catch {
    return
  }
  removingID.value = account.id
  try {
    await wecomcsAccountApi.remove(account.id)
    accounts.value = accounts.value.filter(item => item.id !== account.id)
    ElMessage.success(t('wecomcs.deleteSuccess'))
  } catch {
    ElMessage.error(t('wecomcs.deleteFailed'))
  } finally {
    removingID.value = null
  }
}

function invalidField(value, limit) {
  return !value || value.trim() !== value || /[\r\n]/.test(value) || value.includes('\0') || [...value].length > limit
}

async function save() {
  if (saving.value || loading.value || !form.value) return
  const current = editing.value
  const changes = current ? {} : { ...form.value }
  if (!current && identityFields.some(field => invalidField(changes[field], 100))) {
    return ElMessage.warning(t('wecomcs.invalid'))
  }
  for (const field of credentialFields) {
    const value = form.value[field]
    if (current && !value) continue
    if (field === 'encoding_aes_key') {
      if (!/^[A-Za-z0-9+/]{43}$/.test(value)) return ElMessage.warning(t('wecomcs.invalidKey'))
    } else if (invalidField(value, 200)) return ElMessage.warning(t('wecomcs.invalid'))
    changes[field] = value
  }
  if (current) {
    if (form.value.open_kfid !== current.open_kfid) {
      if (invalidField(form.value.open_kfid, 100)) return ElMessage.warning(t('wecomcs.invalid'))
      changes.open_kfid = form.value.open_kfid
    }
    for (const field of ['status', 'ai_agent_enabled']) {
      if (form.value[field] !== current[field]) changes[field] = form.value[field]
    }
    if (!Object.keys(changes).length) return ElMessage.warning(t('wecomcs.unchanged'))
  }
  saving.value = true
  try {
    const saved = current
      ? await wecomcsAccountApi.update(current.id, changes)
      : await wecomcsAccountApi.create(changes)
    accounts.value = [saved, ...accounts.value.filter(account => account.id !== saved.id)]
    editorVisible.value = false
    form.value = null
    ElMessage.success(t('wecomcs.saved'))
  } catch {
    ElMessage.error(t('wecomcs.saveFailed'))
  } finally {
    saving.value = false
  }
}

onMounted(refresh)
</script>

<style scoped>
.page-header { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 8px; }
.header-actions { display: flex; flex-wrap: wrap; gap: 8px; }
.header-actions .el-button { margin: 0; }
.instructions { margin: 0 0 16px; color: var(--el-text-color-regular); line-height: 1.6; }
.actions { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: 8px; row-gap: 8px; }
.actions .el-button { margin: 0; }
.service-account { margin-top: 16px; padding-top: 16px; border-top: 1px solid var(--el-border-color-light); overflow-wrap: anywhere; }
.summary { display: flex; flex-wrap: wrap; align-items: center; gap: 12px; margin-bottom: 12px; }
strong { display: block; color: var(--el-text-color-primary); overflow-wrap: anywhere; }
dl { display: grid; grid-template-columns: auto minmax(0, 1fr); gap: 8px 16px; }
dt { color: var(--el-text-color-secondary); }
dd { margin: 0; }
code { user-select: all; }
@media (max-width: 540px) {
  dl { grid-template-columns: minmax(0, 1fr); gap: 4px; }
  dd { margin-bottom: 8px; }
}
</style>
