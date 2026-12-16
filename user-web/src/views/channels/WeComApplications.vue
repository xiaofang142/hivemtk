<template>
  <el-dialog
    v-model="visible"
    :title="t(!form ? 'wecomApplication.title' : editingID ? 'wecomApplication.edit' : 'wecomApplication.add')"
    width="min(680px, 94vw)"
    top="6vh"
    :show-close="!saving"
    :close-on-click-modal="!form"
    :close-on-press-escape="!saving"
    destroy-on-close
    @close="form = null"
  >
    <template v-if="!form">
      <p>{{ t('wecomApplication.guide') }}</p>
      <div class="actions">
        <el-button
          type="primary"
          :disabled="loading"
          data-testid="wecom-add"
          @click="openCreate"
        >
          {{ t('wecomApplication.add') }}
        </el-button>
        <el-button
          :loading="loading"
          data-testid="wecom-refresh"
          @click="refresh"
        >
          {{ t('wecomApplication.refresh') }}
        </el-button>
      </div>
      <el-alert
        v-if="loadFailed"
        :title="t('wecomApplication.loadFailed')"
        type="error"
        :closable="false"
      />
      <el-empty
        v-else-if="!loading && !applications.length"
        :description="t('wecomApplication.empty')"
        :image-size="72"
      />
      <article
        v-for="application in applications"
        :key="application.id"
      >
        <strong>{{ application.corp_id }} · AgentID {{ application.agent_id }}</strong>
        <div class="switches">
          <el-tag
            v-for="key in switches"
            :key="key"
            :type="application[key] ? 'success' : 'info'"
          >
            {{ t(`wecomApplication.${key}`) }} · {{ t(application[key] ? 'wecomApplication.enabled' : 'wecomApplication.disabled') }}
          </el-tag>
        </div>
        <div>{{ t('wecomApplication.callback') }}</div>
        <code>{{ callbackPath(application) }}</code>
        <div class="actions">
          <el-button
            :data-testid="`wecom-edit-${application.id}`"
            @click="openEdit(application)"
          >
            {{ t('wecomApplication.edit') }}
          </el-button>
          <el-button
            :loading="refreshingTokenID === application.id"
            :disabled="application.status !== 1 || refreshingTokenID !== null"
            :data-testid="`wecom-token-${application.id}`"
            @click="refreshToken(application)"
          >
            {{ t('wecomApplication.refreshToken') }}
          </el-button>
          <el-button
            type="primary"
            plain
            :disabled="!application.channel_account_id"
            :data-testid="`wecom-policy-${application.id}`"
            @click="openPolicy(application.channel_account_id)"
          >
            {{ t('wecomApplication.policy') }}
          </el-button>
        </div>
      </article>
    </template>
    <el-form
      v-else
      :model="form"
      :disabled="saving"
      label-position="top"
      @submit.prevent="save"
    >
      <p>{{ t(editingID ? 'wecomApplication.rotateHint' : 'wecomApplication.createHint') }}</p>
      <div class="identity">
        <el-form-item
          :label="t('wecomApplication.corp_id')"
          required
        >
          <el-input
            v-model="form.corp_id"
            name="corp_id"
            :readonly="!!editingID"
            maxlength="100"
          />
        </el-form-item>
        <el-form-item
          :label="t('wecomApplication.agent_id')"
          required
        >
          <el-input
            v-model="form.agent_id"
            name="agent_id"
            inputmode="numeric"
            :readonly="!!editingID"
            maxlength="10"
          />
        </el-form-item>
      </div>
      <el-form-item
        v-for="field in credentials"
        :key="field"
        :label="t(`wecomApplication.${field}`)"
        :required="!editingID && (field === 'agent_secret' || field === 'corp_secret' ? false : form.webhook_enabled)"
      >
        <el-input
          v-model="form[field]"
          :name="field"
          :placeholder="editingID ? t('wecomApplication.keep') : t(`wecomApplication.${field}`)"
          type="password"
          autocomplete="new-password"
          show-password
        />
      </el-form-item>
      <div class="switches">
        <el-switch
          v-if="editingID"
          v-model="form.status"
          :active-value="1"
          :inactive-value="0"
          :active-text="t('wecomApplication.status')"
          data-testid="wecom-status"
        />
        <el-switch
          v-model="form.webhook_enabled"
          :active-text="t('wecomApplication.webhook_enabled')"
          data-testid="wecom-webhook"
          @change="enabled => { if (!enabled) form.ai_agent_enabled = false }"
        />
        <el-switch
          v-model="form.ai_agent_enabled"
          :active-text="t('wecomApplication.ai_agent_enabled')"
          :disabled="!form.webhook_enabled"
          data-testid="wecom-ai"
        />
      </div>
      <p>{{ t('wecomApplication.policyHint') }}</p>
    </el-form>
    <template
      v-if="form"
      #footer
    >
      <el-button
        :disabled="saving"
        @click="form = null"
      >
        {{ t('wecomApplication.cancel') }}
      </el-button>
      <el-button
        type="primary"
        :disabled="loading"
        :loading="saving"
        data-testid="wecom-save"
        @click="save"
      >
        {{ t('wecomApplication.save') }}
      </el-button>
    </template>
  </el-dialog>
</template>

<script setup>
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage } from 'element-plus'
import { wecomAccountApi } from '@/api/wecomAccount'

const emit = defineEmits(['policy', 'created'])
const { t } = useI18n()
const credentials = ['agent_secret', 'corp_secret', 'callback_token', 'encoding_aes_key']
const switches = ['status', 'webhook_enabled', 'ai_agent_enabled']
const applications = ref([])
const linkedAccounts = computed(() => new Map(applications.value
  .filter(application => application.channel_account_id)
  .map(application => [application.channel_account_id, application])))
const visible = ref(false)
const loading = ref(false)
const loadFailed = ref(false)
const saving = ref(false)
const refreshingTokenID = ref(null)
const editingID = ref(null)
const form = ref(null)
let refreshRevision = 0

function callbackPath(application) {
  if (!application.id || !application.channel_account_id || !application.identify_code) return t('wecomApplication.missingLink')
  return `/api/webhook/wecom/${application.id}?identify_code=${encodeURIComponent(application.identify_code)}`
}

async function refresh() {
  const revision = ++refreshRevision
  applications.value = []
  loading.value = true
  loadFailed.value = false
  try {
    const list = await wecomAccountApi.listApplications()
    if (!Array.isArray(list)) throw new Error(t('wecomApplication.loadFailed'))
    if (revision === refreshRevision) applications.value = list
  } catch {
    if (revision === refreshRevision) loadFailed.value = true
  } finally {
    if (revision === refreshRevision) loading.value = false
  }
}

async function refreshToken(application) {
  if (application.status !== 1 || refreshingTokenID.value !== null) return
  refreshingTokenID.value = application.id
  try {
    await wecomAccountApi.refreshAccount(application.id)
    ElMessage.success(t('wecomApplication.tokenRefreshed'))
  } catch {
    ElMessage.error(t('wecomApplication.refreshTokenFailed'))
  } finally {
    refreshingTokenID.value = null
  }
}

function open() {
  form.value = null
  visible.value = true
}

function openCreate() {
  editingID.value = null
  form.value = {
    corp_id: '', agent_id: '', agent_secret: '', corp_secret: '', callback_token: '', encoding_aes_key: '',
    webhook_enabled: true, ai_agent_enabled: false
  }
  visible.value = true
}

function openEdit(application) {
  editingID.value = application.id
  form.value = {
    corp_id: application.corp_id, agent_id: String(application.agent_id), status: application.status,
    agent_secret: '', corp_secret: '', callback_token: '', encoding_aes_key: '',
    webhook_enabled: application.webhook_enabled, ai_agent_enabled: application.webhook_enabled && application.ai_agent_enabled
  }
}

function openPolicy(channelAccountID) {
  visible.value = false
  emit('policy', channelAccountID)
}

async function save() {
  if (saving.value || loading.value || !form.value) return
  const current = form.value
  if (!/^[1-9]\d{0,9}$/.test(current.agent_id) || Number(current.agent_id) > 2147483647) {
    return ElMessage.warning(t('wecomApplication.invalidAgent'))
  }
  const changes = { ...current, agent_id: Number(current.agent_id) }
  if (!changes.corp_id || !editingID.value && ((!changes.agent_secret && !changes.corp_secret) || changes.webhook_enabled && (!changes.callback_token || !changes.encoding_aes_key))) {
    return ElMessage.warning(t('wecomApplication.required'))
  }
  if (changes.encoding_aes_key && !/^[A-Za-z0-9+/]{43}$/.test(changes.encoding_aes_key)) {
    return ElMessage.warning(t('wecomApplication.invalidKey'))
  }
  if ([changes.corp_id, changes.agent_secret, changes.corp_secret, changes.callback_token].some(value => /[\s\0]/.test(value || '')) ||
    changes.corp_id.length > 100 || (changes.agent_secret || '').length > 200 || (changes.corp_secret || '').length > 200 || (changes.callback_token || '').length > 100) {
    return ElMessage.warning(t('wecomApplication.invalid'))
  }
  for (const field of credentials) {
    if (!changes[field]) delete changes[field]
  }
  saving.value = true
  try {
    const saved = editingID.value
      ? await wecomAccountApi.updateAccount(editingID.value, changes)
      : await wecomAccountApi.createAccount(changes)
    applications.value = [saved, ...applications.value.filter(application => application.id !== saved.id)]
    form.value = null
    if (!editingID.value) emit('created')
    ElMessage.success(t('wecomApplication.saved'))
  } catch {
    ElMessage.error(t('wecomApplication.saveFailed'))
  } finally {
    saving.value = false
  }
}

onMounted(refresh)
defineExpose({ open, openCreate, refresh, linkedAccounts })
</script>

<style scoped>
p { margin: 0 0 16px; line-height: 1.6; color: var(--el-text-color-regular); }
.identity { display: grid; gap: 0 16px; grid-template-columns: repeat(auto-fit, minmax(min(100%, 220px), 1fr)); }
.switches, .actions { display: flex; align-items: center; gap: 8px 16px; flex-wrap: wrap; margin: 12px 0; }
.actions { justify-content: flex-end; }
.actions .el-button { margin: 0; }
article { border-top: 1px solid var(--el-border-color-light); padding-top: 16px; overflow-wrap: anywhere; }
strong { color: var(--el-text-color-primary); }
code { display: block; padding: 8px; margin-top: 6px; background: var(--el-fill-color-light); user-select: all; }
</style>
