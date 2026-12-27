<template>
  <section class="reply-group-grants reply-group-grants-guide">
    <el-alert
      :title="$t('replyAuthorization.scopeHint')"
      type="info"
      :closable="false"
      show-icon
    />

    <el-form
      class="reply-group-grant-form"
      label-position="top"
      size="small"
    >
      <el-form-item :label="$t('replyAuthorization.groupId')">
        <el-input
          v-model="groupId"
          data-testid="reply-grant-group-id"
          :placeholder="$t('replyAuthorization.groupIdHint')"
        />
      </el-form-item>
      <el-form-item :label="$t('replyAuthorization.groupName')">
        <el-input v-model="groupName" />
      </el-form-item>
      <el-form-item :label="$t('replyAuthorization.topics')">
        <el-input
          v-model="topicsText"
          type="textarea"
          :rows="2"
          data-testid="reply-grant-topics"
          :placeholder="$t('replyAuthorization.listHint')"
        />
      </el-form-item>
      <el-form-item :label="$t('replyAuthorization.helpExpressions')">
        <el-input
          v-model="helpExpressionsText"
          type="textarea"
          :rows="2"
          data-testid="reply-grant-help-expressions"
          :placeholder="$t('replyAuthorization.listHint')"
        />
      </el-form-item>
      <el-form-item :label="$t('replyAuthorization.exclusions')">
        <el-input
          v-model="exclusionsText"
          type="textarea"
          :rows="2"
          data-testid="reply-grant-exclusions"
          :placeholder="$t('replyAuthorization.listHint')"
        />
      </el-form-item>
      <el-button
        type="primary"
        :loading="saving"
        data-testid="reply-grant-save"
        @click="saveGrant"
      >
        {{ $t('replyAuthorization.save') }}
      </el-button>
    </el-form>

    <el-table
      v-loading="loading"
      :data="grants"
      row-key="id"
      size="small"
      data-testid="reply-grant-list"
    >
      <el-table-column
        prop="group_id"
        :label="$t('replyAuthorization.groupId')"
        min-width="150"
      />
      <el-table-column
        prop="group_name"
        :label="$t('replyAuthorization.groupName')"
        min-width="110"
      />
      <el-table-column
        prop="agent_id"
        :label="$t('replyAuthorization.agent')"
        width="90"
      />
      <el-table-column
        prop="version"
        :label="$t('replyAuthorization.version')"
        width="75"
      />
      <el-table-column
        :label="$t('replyAuthorization.scope')"
        min-width="160"
      >
        <template #default="{ row }">
          {{ row.topics?.join('、') }}
        </template>
      </el-table-column>
      <el-table-column
        :label="$t('replyAuthorization.helpExpressions')"
        min-width="160"
      >
        <template #default="{ row }">
          {{ row.help_expressions?.join('、') }}
        </template>
      </el-table-column>
      <el-table-column
        :label="$t('replyAuthorization.exclusions')"
        min-width="120"
      >
        <template #default="{ row }">
          {{ row.exclusions?.join('、') || $t('replyAuthorization.none') }}
        </template>
      </el-table-column>
      <el-table-column
        :label="$t('replyAuthorization.status')"
        min-width="170"
      >
        <template #default="{ row }">
          <div class="reply-grant-status">
            <el-tag
              :type="row.revoked_at ? 'info' : 'success'"
              size="small"
            >
              {{ row.revoked_at ? $t('replyAuthorization.revoked') : $t('replyAuthorization.active') }}
            </el-tag>
            <time>{{ row.revoked_at || row.created_at }}</time>
          </div>
        </template>
      </el-table-column>
      <el-table-column
        :label="$t('replyAuthorization.actions')"
        width="100"
      >
        <template #default="{ row }">
          <el-button
            v-if="!row.revoked_at"
            link
            type="danger"
            :data-testid="`reply-grant-revoke-${row.id}`"
            :loading="revokingId === row.id"
            @click="revokeGrant(row)"
          >
            {{ $t('replyAuthorization.revoke') }}
          </el-button>
        </template>
      </el-table-column>
      <template #empty>
        <el-empty
          :description="$t('replyAuthorization.emptyHint')"
          :image-size="56"
        />
      </template>
    </el-table>
  </section>
</template>

<script setup>
import { ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { useI18n } from 'vue-i18n'
import { createReplyGroupGrant, listReplyGroupGrants, revokeReplyGroupGrant } from '@/api/replyAuthorization'

const props = defineProps({
  accountId: { type: Number, required: true },
  groupCode: { type: String, required: true },
  agentId: { type: Number, required: true }
})
const { t } = useI18n()

const grants = ref([])
const loading = ref(false)
const saving = ref(false)
const revokingId = ref(null)
const groupId = ref('')
const groupName = ref('')
const topicsText = ref('')
const helpExpressionsText = ref('')
const exclusionsText = ref('')

function expressions(value) {
  return value.split(/\r?\n/).map(item => item.trim()).filter(Boolean)
}

async function loadGrants() {
  if (!props.accountId || !props.groupCode || !props.agentId) return
  loading.value = true
  try {
    const response = await listReplyGroupGrants(props.accountId)
    const list = response?.list || response
    grants.value = Array.isArray(list) ? list : []
  } catch {
    ElMessage.error(t('replyAuthorization.loadFailed'))
  } finally {
    loading.value = false
  }
}

async function saveGrant() {
  if (saving.value || !props.accountId || !props.groupCode || !props.agentId) return
  saving.value = true
  try {
    const grant = {
      group_code: props.groupCode,
      group_id: groupId.value.trim(),
      agent_id: props.agentId,
      topics: expressions(topicsText.value),
      help_expressions: expressions(helpExpressionsText.value),
      exclusions: expressions(exclusionsText.value)
    }
    if (groupName.value.trim()) grant.group_name = groupName.value.trim()
    await createReplyGroupGrant(props.accountId, grant)
    groupId.value = ''
    groupName.value = ''
    topicsText.value = ''
    helpExpressionsText.value = ''
    exclusionsText.value = ''
    await loadGrants()
  } catch {
    ElMessage.error(t('replyAuthorization.saveFailed'))
  } finally {
    saving.value = false
  }
}

async function revokeGrant(grant) {
  if (revokingId.value || grant.revoked_at) return
  revokingId.value = grant.id
  try {
    await revokeReplyGroupGrant(props.accountId, grant.id)
    await loadGrants()
  } catch {
    ElMessage.error(t('replyAuthorization.revokeFailed'))
  } finally {
    revokingId.value = null
  }
}

watch(() => [props.accountId, props.groupCode, props.agentId], loadGrants, { immediate: true })
</script>

<style scoped>
.reply-group-grants { display: grid; gap: 12px; width: 100%; }
.reply-group-grant-form { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 0 12px; }
.reply-group-grant-form .el-form-item:nth-last-of-type(-n + 2) { grid-column: 1 / -1; }
.reply-grant-status { display: grid; gap: 4px; justify-items: start; }
.reply-grant-status time { color: var(--el-text-color-secondary); font-size: 12px; }
</style>
