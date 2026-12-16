<template>
  <el-dialog
    v-model="dialogVisible"
    :title="policyTitle || t('channels.messagePolicyTitle')"
    width="min(680px, 94vw)"
    top="5vh"
    @close="onClosed"
  >
    <el-form
      :disabled="!detailReady || saving"
      label-width="130px"
      size="small"
      @submit.prevent="save"
    >
      <el-divider content-position="left">
        {{ policyTitle || t('channels.messagePolicyTitle') }}
      </el-divider>
      <p class="hint">
        {{ policyHint || messagePolicyHint }}
      </p>
      <el-form-item
        v-if="supportsGroupPolicy"
        :label="t('channels.groupReplyEnabled')"
      >
        <el-switch
          v-model="form.group_reply_enabled"
          data-testid="group-reply-enabled"
        />
      </el-form-item>
      <el-form-item
        v-if="supportsGroupPolicy && form.group_reply_enabled"
        :label="t('channels.groupReplyThreshold')"
      >
        <el-input-number
          v-model="form.group_reply_message_threshold"
          data-testid="group-reply-threshold"
          :min="1"
          :max="10000"
          :precision="0"
        />
        <span class="hint">{{ t('channels.replyThresholdHint') }}</span>
      </el-form-item>
      <el-form-item
        v-if="userStore.isAdmin && accountID && savedGroupReplyEnabled && form.group_reply_enabled && baseAccount.auto_reply_agent_id && platform"
        class="reply-group-grants-field"
        :label="t('replyAuthorization.groupGrants')"
      >
        <ReplyGroupGrants
          :account-id="accountID"
          :platform="platform"
          :agent-id="baseAccount.auto_reply_agent_id"
        />
      </el-form-item>
      <el-form-item :label="t('channels.privateReplyEnabled')">
        <el-switch
          v-model="form.private_reply_enabled"
          data-testid="private-reply-enabled"
        />
      </el-form-item>
      <el-form-item
        v-if="form.private_reply_enabled"
        :label="t('channels.privateReplyThreshold')"
      >
        <el-input-number
          v-model="form.private_reply_message_threshold"
          data-testid="private-reply-threshold"
          :min="1"
          :max="10000"
          :precision="0"
        />
        <span class="hint">{{ t('channels.replyThresholdHint') }}</span>
      </el-form-item>
      <el-form-item :label="t('channels.privateLeadEnabled')">
        <el-switch
          v-model="form.private_lead_enabled"
          data-testid="private-lead-enabled"
        />
      </el-form-item>
      <el-form-item
        v-if="form.private_lead_enabled"
        :label="t('channels.privateLeadThreshold')"
      >
        <el-input-number
          v-model="form.private_lead_message_threshold"
          data-testid="private-lead-threshold"
          :min="1"
          :max="10000"
          :precision="0"
        />
        <span class="hint">{{ t('channels.messageThresholdHint') }}</span>
      </el-form-item>
      <el-form-item :label="t('navigationGuide.pages.channelAccount.privateProfile')">
        <el-switch
          v-model="form.private_profile_enabled"
          data-testid="private-profile-enabled"
        />
      </el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="dialogVisible = false">
        {{ t('wecomApplication.cancel') }}
      </el-button>
      <el-button
        type="primary"
        :loading="saving"
        :disabled="!detailReady"
        data-testid="account-save"
        @click="save"
      >
        {{ t('wecomApplication.save') }}
      </el-button>
    </template>
  </el-dialog>
</template>

<script setup>
import { computed, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage } from 'element-plus'
import channelAccountApi from '@/api/channelAccount.js'
import ReplyGroupGrants from '@/components/ReplyGroupGrants.vue'
import { useUserStore } from '@/stores/user'

const emit = defineEmits(['saved'])
const { t } = useI18n()
const userStore = useUserStore()
const defaultMessagePolicy = {
  group_reply_enabled: false,
  group_reply_message_threshold: 20,
  group_lead_enabled: false,
  group_lead_message_threshold: 20,
  group_profile_enabled: false,
  private_reply_enabled: false,
  private_reply_message_threshold: 2,
  private_lead_enabled: false,
  private_lead_message_threshold: 2,
  private_profile_enabled: false
}
const messagePolicyHint = computed(() => t('channels.messagePolicyHint', defaultMessagePolicy))
const dialogVisible = ref(false)
const detailReady = ref(false)
const saving = ref(false)
const accountID = ref(null)
const baseAccount = ref({})
const savedGroupReplyEnabled = ref(false)
const policyTitle = ref('')
const policyHint = ref('')
const supportsGroupPolicy = ref(true)
const platform = ref('')
const form = reactive({ ...defaultMessagePolicy })
let openRevision = 0

function messagePolicyFrom(account) {
  return Object.fromEntries(Object.entries(defaultMessagePolicy).map(([key, fallback]) => [key, account?.[key] ?? fallback]))
}

function fillPolicy(account) {
  Object.assign(form, messagePolicyFrom(account))
  savedGroupReplyEnabled.value = !!account?.group_reply_enabled
  if (!supportsGroupPolicy.value) {
    form.group_reply_enabled = false
    form.group_lead_enabled = false
    form.group_profile_enabled = false
  }
}

async function open(channelAccountID, options = {}) {
  const revision = ++openRevision
  accountID.value = channelAccountID
  baseAccount.value = {}
  policyTitle.value = options.policyTitle || ''
  policyHint.value = options.policyHint || ''
  supportsGroupPolicy.value = options.supportsGroup !== false
  platform.value = options.platform || ''
  detailReady.value = false
  saving.value = false
  Object.assign(form, defaultMessagePolicy)
  dialogVisible.value = true
  try {
    const detail = await channelAccountApi.getAccount(channelAccountID)
    if (revision !== openRevision || !dialogVisible.value) return
    if (!detail || (detail.id != null && detail.id !== channelAccountID)) throw new Error('渠道账号不存在')
    baseAccount.value = detail
    fillPolicy(detail)
    detailReady.value = true
  } catch (e) {
    if (revision !== openRevision || !dialogVisible.value) return
    ElMessage.warning('加载账号完整信息失败：' + (e?.message || '未知错误'))
  }
}

function onClosed() {
  openRevision += 1
  detailReady.value = false
  baseAccount.value = {}
  accountID.value = null
}

async function save() {
  if (!detailReady.value || saving.value || !accountID.value) return
  const base = baseAccount.value
  const policy = supportsGroupPolicy.value
    ? messagePolicyFrom(form)
    : { ...messagePolicyFrom(form), group_reply_enabled: false, group_lead_enabled: false, group_profile_enabled: false }
  const payload = {
    ...policy,
    channel_id: base.channel_id,
    name: base.name,
    remark: base.remark || '',
    self_identify_name: base.self_identify_name || '',
    status: base.status,
    auto_reply_agent_id: base.auto_reply_agent_id || null,
    lead_mining_agent_id: base.lead_mining_agent_id || null,
    customer_profile_agent_id: base.customer_profile_agent_id || null,
    owner_user_ids: Array.isArray(base.owner_user_ids) ? base.owner_user_ids.map(String) : [],
    data_scope: base.data_scope || ''
  }
  saving.value = true
  try {
    await channelAccountApi.updateAccount(accountID.value, payload)
    ElMessage.success('保存成功')
    dialogVisible.value = false
    emit('saved')
  } catch (e) {
    ElMessage.error('保存失败：' + (e?.message || '未知错误'))
  } finally {
    saving.value = false
  }
}

defineExpose({ open })
</script>

<style scoped>
.hint { margin-left: 12px; color: #909399; font-size: 12px; }
</style>
