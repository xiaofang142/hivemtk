<template>
  <div class="channel-account-manage">
    <el-card shadow="never">
      <template #header>
        <div class="card-header">
          <span>渠道账号管理</span>
          <div class="account-actions">
            <el-button
              v-if="permission.isAdmin"
              size="small"
              data-testid="wecom-open"
              @click="applicationDialog.open()"
            >
              {{ t('wecomApplication.title') }}
            </el-button>
            <el-button
              v-if="permission.isAdmin"
              size="small"
              data-testid="wecomcs-open"
              @click="serviceDialog.open()"
            >
              {{ t('wecomcs.title') }}
            </el-button>
            <el-button
              type="primary"
              size="small"
              data-testid="account-create"
              @click="openCreate"
            >
              <el-icon><Plus /></el-icon>新增账号
            </el-button>
          </div>
        </div>
      </template>

      <p
        class="hint account-message-policy-guide"
        data-testid="account-message-policy-guide"
      >
        {{ messagePolicyHint }}
      </p>
      <el-form
        :inline="true"
        :model="filter"
        size="small"
      >
        <el-form-item label="渠道">
          <ChannelSelect
            v-model="filter.channel_id"
            value-key="id"
            include-disabled
            placeholder="全部渠道"
            style="width: 180px"
          />
        </el-form-item>
        <el-form-item label="关键字">
          <el-input
            v-model="filter.keyword"
            placeholder="账号名称/识别码"
            clearable
            @clear="loadList"
            @keyup.enter="loadList"
          />
        </el-form-item>
        <el-form-item>
          <el-button
            type="primary"
            @click="loadList"
          >
            查询
          </el-button>
          <el-button @click="resetFilter">
            重置
          </el-button>
        </el-form-item>
      </el-form>

      <el-table
        v-loading="loading"
        :data="accounts"
        stripe
        size="small"
        border
      >
        <template #empty>
          <span data-testid="accounts-empty">{{ $t('channels.accountsEmptyHint') }}</span>
        </template>
        <el-table-column
          prop="id"
          label="ID"
          width="70"
          align="center"
        />
        <el-table-column
          prop="name"
          label="账号名称"
          min-width="140"
          show-overflow-tooltip
        />
        <el-table-column
          label="渠道"
          width="130"
        >
          <template #default="{ row }">
            {{ catalog.channelLabel(row.channel_id) }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('channels.platformLink')"
          width="170"
        >
          <template #default="{ row }">
            <template v-if="catalogAccount(row)?.platform">
              <span v-if="catalogAccount(row).platform_account_id">{{ t('channels.platformAccountRef', { id: catalogAccount(row).platform_account_id }) }}</span>
              <span v-else>{{ t('channels.platformUnlinked') }}</span>
              <el-tag
                size="small"
                :type="catalogAccount(row).credential_ready ? 'success' : 'warning'"
                class="platform-status"
              >
                {{ catalogAccount(row).credential_ready ? t('channels.credentialReady') : t('channels.credentialPending') }}
              </el-tag>
            </template>
            <span v-else>—</span>
          </template>
        </el-table-column>
        <el-table-column
          prop="identify_code"
          label="识别码"
          min-width="150"
          show-overflow-tooltip
        />
        <el-table-column
          :label="$t('channels.senderNameMarkColumn')"
          min-width="130"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            <span v-if="row.self_identify_name">{{ row.self_identify_name }}</span>
            <span
              v-else
              class="hint"
            >{{ $t('channels.unmarked') }}</span>
          </template>
        </el-table-column>
        <el-table-column
          label="自动回复"
          width="100"
          align="center"
        >
          <template #default="{ row }">
            <el-tag
              :type="replyState(row) === 'enabled' ? 'success' : 'info'"
              :data-testid="`reply-state-${row.id}`"
              size="small"
            >
              {{ t(`wecomcs.${replyState(row)}`) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="线索发现"
          width="100"
          align="center"
        >
          <template #default="{ row }">
            <el-tag
              :type="accountModuleEnabled(row, 'lead') ? 'success' : 'info'"
              size="small"
            >
              {{ accountModuleEnabled(row, 'lead') ? '启用' : '关闭' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="客户画像"
          width="100"
          align="center"
        >
          <template #default="{ row }">
            <el-tag
              :type="accountModuleEnabled(row, 'profile') ? 'success' : 'info'"
              size="small"
            >
              {{ accountModuleEnabled(row, 'profile') ? '启用' : '关闭' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="状态"
          width="80"
          align="center"
        >
          <template #default="{ row }">
            <el-tag
              :type="row.status === 1 ? 'success' : 'info'"
              size="small"
            >
              {{ row.status === 1 ? '启用' : '停用' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="操作"
          width="200"
          align="center"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              size="small"
              @click="openEdit(row)"
            >
              编辑
            </el-button>
            <el-button
              link
              type="primary"
              size="small"
              @click="openCrossRef(row)"
            >
              交叉引用
            </el-button>
            <el-button
              v-if="permission.isAdmin || (catalog.channelById[row.channel_id] && !managedChannel(row))"
              link
              type="warning"
              size="small"
              :data-testid="`rotate-${row.id}`"
              :loading="rotatingId === row.id"
              @click="onRotateCode(row)"
            >
              重置识别码
            </el-button>
            <el-button
              link
              :type="row.status === 1 ? 'warning' : 'success'"
              size="small"
              @click="onToggleStatus(row)"
            >
              {{ row.status === 1 ? '停用' : '启用' }}
            </el-button>
            <el-button
              v-if="catalog.channelById[row.channel_id] && !managedChannel(row) && !catalogAccount(row)?.platform"
              link
              type="danger"
              size="small"
              @click="onDelete(row)"
            >
              删除
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-dialog
      v-model="dialogVisible"
      :title="editingId ? '编辑渠道账号' : '新增渠道账号'"
      width="min(680px, 94vw)"
      top="5vh"
    >
      <el-form
        :model="form"
        :disabled="!detailReady || saving"
        label-width="130px"
        size="small"
      >
        <el-form-item
          label="所属渠道"
          required
        >
          <ChannelSelect
            :model-value="form.channel_id"
            value-key="id"
            :disabled="!!editingManagedChannel || editingPlatformAccount"
            placeholder="请选择渠道"
            style="width: 100%"
            @change="selectAccountChannel"
          />
        </el-form-item>
        <el-form-item
          label="账号名称"
          required
        >
          <el-input
            v-model="form.name"
            placeholder="请输入账号名称"
          />
        </el-form-item>
        <el-form-item
          v-if="!editingManagedChannel"
          :label="$t('channels.senderNameMark')"
          required
        >
          <el-input
            v-model="form.self_identify_name"
            :placeholder="$t('channels.senderNameMarkPlaceholder')"
          />
          <span class="hint">{{ $t('channels.senderNameMarkHint') }}</span>
        </el-form-item>
        <el-form-item label="备注">
          <el-input
            v-model="form.remark"
            type="textarea"
            :rows="2"
          />
        </el-form-item>
        <el-form-item label="负责人">
          <el-select
            v-model="form.ownerUserIDs"
            multiple
            filterable
            clearable
            placeholder="选择该账号的负责人（线索通知收件人）"
            style="width: 100%"
            data-testid="owner-user-select"
          >
            <el-option
              v-for="opt in ownerOptions"
              :key="opt.value"
              :label="opt.label"
              :value="opt.value"
              :disabled="opt.disabled"
            />
          </el-select>
          <span class="hint">负责人就是该账号线索通知的唯一收件人；其企微/飞书/TG 身份在「人员管理」里配置。历史手填的非员工 ID 会原样保留。</span>
        </el-form-item>
        <el-form-item label="账号状态">
          <el-switch
            v-model="form.statusOn"
            active-text="启用"
            inactive-text="停用"
          />
        </el-form-item>

        <el-divider content-position="left">
          自动回复智能体
        </el-divider>
        <el-form-item label="启用自动回复">
          <el-switch
            v-model="form.autoReplyOn"
            @change="onAutoReplyToggle"
          />
          <span class="hint">关闭后该账号不触发意图识别/拟人工回复，不影响线索发现</span>
        </el-form-item>
        <el-form-item
          v-if="form.autoReplyOn"
          label="绑定智能体"
        >
          <el-select
            v-model="form.auto_reply_agent_id"
            clearable
            placeholder="选择自动回复智能体"
            style="width: 100%"
          >
            <el-option
              v-for="a in autoReplyAgents"
              :key="a.id"
              :label="a.name"
              :value="a.id"
            />
          </el-select>
        </el-form-item>

        <el-divider content-position="left">
          线索发现智能体
        </el-divider>
        <el-form-item label="启用线索发现">
          <el-switch
            v-model="form.leadMiningOn"
            @change="onLeadMiningToggle"
          />
          <span class="hint">{{ $t('channels.leadMiningHint') }}</span>
        </el-form-item>
        <el-form-item
          v-if="form.leadMiningOn"
          label="绑定智能体"
        >
          <el-select
            v-model="form.lead_mining_agent_id"
            clearable
            placeholder="选择线索发现智能体"
            style="width: 100%"
          >
            <el-option
              v-for="a in leadMiningAgents"
              :key="a.id"
              :label="a.name"
              :value="a.id"
            />
          </el-select>
        </el-form-item>

        <el-divider content-position="left">
          客户画像智能体
        </el-divider>
        <el-form-item label="启用客户画像">
          <el-switch
            v-model="form.profileAgentOn"
            @change="onProfileToggle"
          />
          <span class="hint">{{ t(editingManagedChannel ? editingManagedChannel.keyPrefix + 'profileHint' : 'navigationGuide.pages.channelAccount.profileTrigger') }}</span>
        </el-form-item>
        <el-form-item
          v-if="form.profileAgentOn"
          label="绑定智能体"
        >
          <el-select
            v-model="form.customer_profile_agent_id"
            clearable
            placeholder="选择客户画像智能体"
            style="width: 100%"
          >
            <el-option
              v-for="a in profileAgents"
              :key="a.id"
              :label="a.name"
              :value="a.id"
            />
          </el-select>
        </el-form-item>
        <el-divider content-position="left">
          {{ t(editingManagedChannel ? editingManagedChannel.keyPrefix + 'policy' : 'channels.messagePolicyTitle') }}
        </el-divider>
        <p class="hint">
          {{ editingManagedChannel ? t(editingManagedChannel.keyPrefix + 'policyHint') : messagePolicyHint }}
        </p>
        <el-form-item
          v-if="supportsGroupPolicy"
          :label="$t('channels.groupReplyEnabled')"
        >
          <el-switch
            v-model="form.group_reply_enabled"
            data-testid="group-reply-enabled"
          />
        </el-form-item>
        <el-form-item
          v-if="supportsGroupPolicy && form.group_reply_enabled"
          :label="$t('channels.groupReplyThreshold')"
        >
          <el-input-number
            v-model="form.group_reply_message_threshold"
            data-testid="group-reply-threshold"
            :min="1"
            :max="10000"
            :precision="0"
          />
          <span class="hint">{{ $t('channels.replyThresholdHint') }}</span>
        </el-form-item>
        <el-form-item
          v-if="userStore.isAdmin && editingId && savedGroupReplyEnabled && form.group_reply_enabled && form.autoReplyOn && form.auto_reply_agent_id && replyGrantPlatform"
          class="reply-group-grants-field"
          :label="$t('replyAuthorization.groupGrants')"
        >
          <ReplyGroupGrants
            :account-id="editingId"
            :platform="replyGrantPlatform"
            :agent-id="form.auto_reply_agent_id"
          />
        </el-form-item>
        <el-form-item
          v-if="!editingManagedChannel"
          :label="$t('channels.groupLeadEnabled')"
        >
          <el-switch
            v-model="form.group_lead_enabled"
            data-testid="group-lead-enabled"
          />
        </el-form-item>
        <el-form-item
          v-if="!editingManagedChannel && form.group_lead_enabled"
          :label="$t('channels.groupLeadThreshold')"
        >
          <el-input-number
            v-model="form.group_lead_message_threshold"
            data-testid="group-lead-threshold"
            :min="1"
            :max="10000"
            :precision="0"
          />
          <span class="hint">{{ $t('channels.messageThresholdHint') }}</span>
        </el-form-item>
        <el-form-item :label="$t('channels.privateReplyEnabled')">
          <el-switch
            v-model="form.private_reply_enabled"
            data-testid="private-reply-enabled"
          />
        </el-form-item>
        <el-form-item
          v-if="form.private_reply_enabled"
          :label="$t('channels.privateReplyThreshold')"
        >
          <el-input-number
            v-model="form.private_reply_message_threshold"
            data-testid="private-reply-threshold"
            :min="1"
            :max="10000"
            :precision="0"
          />
          <span class="hint">{{ $t('channels.replyThresholdHint') }}</span>
        </el-form-item>
        <el-form-item :label="$t('channels.privateLeadEnabled')">
          <el-switch
            v-model="form.private_lead_enabled"
            data-testid="private-lead-enabled"
          />
        </el-form-item>
        <el-form-item
          v-if="form.private_lead_enabled"
          :label="$t('channels.privateLeadThreshold')"
        >
          <el-input-number
            v-model="form.private_lead_message_threshold"
            data-testid="private-lead-threshold"
            :min="1"
            :max="10000"
            :precision="0"
          />
          <span class="hint">{{ $t('channels.messageThresholdHint') }}</span>
        </el-form-item>
        <el-form-item
          v-if="!editingManagedChannel"
          :label="$t('navigationGuide.pages.channelAccount.groupProfile')"
        >
          <el-switch
            v-model="form.group_profile_enabled"
            data-testid="group-profile-enabled"
          />
        </el-form-item>
        <el-form-item :label="$t('navigationGuide.pages.channelAccount.privateProfile')">
          <el-switch
            v-model="form.private_profile_enabled"
            data-testid="private-profile-enabled"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">
          取消
        </el-button>
        <el-button
          type="primary"
          :loading="saving"
          :disabled="!detailReady"
          data-testid="account-save"
          @click="onSave"
        >
          保存
        </el-button>
      </template>
    </el-dialog>

    <WeComCSAccounts
      v-if="permission.isAdmin"
      ref="serviceDialog"
      @policy="openEdit({ id: $event })"
      @created="refreshAccounts"
    />
    <WeComApplications
      v-if="permission.isAdmin"
      ref="applicationDialog"
      @policy="openEdit({ id: $event })"
      @created="refreshAccounts"
    />

    <el-dialog
      v-model="crossRefVisible"
      title="共享上下文与交叉引用"
      width="760px"
      top="5vh"
    >
      <el-form
        :inline="true"
        size="small"
      >
        <el-form-item label="会话ID">
          <el-input
            v-model="crossRefConvId"
            placeholder="external_conversation_id"
            style="width: 300px"
          />
        </el-form-item>
        <el-form-item>
          <el-button
            type="primary"
            @click="loadCrossRef"
          >
            查看
          </el-button>
        </el-form-item>
      </el-form>
      <el-descriptions
        v-if="crossRef"
        :column="2"
        border
        size="small"
      >
        <el-descriptions-item label="账号ID">
          {{ crossRef.channel_account_id }}
        </el-descriptions-item>
        <el-descriptions-item label="会话ID">
          {{ crossRef.conversation_id }}
        </el-descriptions-item>
        <el-descriptions-item
          label="共享标签"
          :span="2"
        >
          <el-tag
            v-for="(tag, i) in crossRef.tags"
            :key="i"
            size="small"
            style="margin-right: 6px"
          >
            {{ tag }}
          </el-tag>
          <span v-if="!crossRef.tags || !crossRef.tags.length">-</span>
        </el-descriptions-item>
        <el-descriptions-item
          label="摘要"
          :span="2"
        >
          {{ crossRef.summary || '-' }}
        </el-descriptions-item>
      </el-descriptions>
      <el-divider content-position="left">
        自动回复侧备注
      </el-divider>
      <div class="note-list">
        <el-tag
          v-for="(n, i) in crossRef?.auto_reply_notes || []"
          :key="i"
          type="warning"
          size="small"
        >
          {{ n }}
        </el-tag>
        <span v-if="!crossRef?.auto_reply_notes?.length">暂无</span>
      </div>
      <el-divider content-position="left">
        线索发现侧备注
      </el-divider>
      <div class="note-list">
        <el-tag
          v-for="(n, i) in crossRef?.lead_mining_notes || []"
          :key="i"
          type="success"
          size="small"
        >
          {{ n }}
        </el-tag>
        <span v-if="!crossRef?.lead_mining_notes?.length">暂无</span>
      </div>
      <el-divider content-position="left">
        群成员角色（多成员聚合）
      </el-divider>
      <div class="note-list">
        <el-tag
          v-for="(role, sid, i) in crossRef?.member_roles || {}"
          :key="i"
          size="small"
        >
          {{ sid }}: {{ role }}
        </el-tag>
        <span v-if="!crossRef || !Object.keys(crossRef.member_roles || {}).length">暂无</span>
      </div>
    </el-dialog>
  </div>
</template>

<script setup>
import { ref, reactive, onMounted, computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Plus } from '@element-plus/icons-vue'
import channelAccountApi from '@/api/channelAccount.js'
import channelCatalogApi from '@/api/channelCatalog.js'
import channelIdentifyCodeApi from '@/api/channelIdentifyCode.js'
import { listAgents } from '@/api/aiAgent.js'
import { filterReplyAiAgents } from '@/constants/aiAgentType'
import { customerProfileAgentApi } from '@/api/customerProfileAgent'
import { listSystemUsers } from '@/api/systemUser.js'
import ChannelSelect from '@/components/ChannelSelect.vue'
import ReplyGroupGrants from '@/components/ReplyGroupGrants.vue'
import { useChannelCatalogStore } from '@/stores/channelCatalog'
import { usePermissionStore } from '@/stores/permission'
import { useUserStore } from '@/stores/user'
import WeComCSAccounts from './WeComCSAccounts.vue'
import WeComApplications from './WeComApplications.vue'

const catalog = useChannelCatalogStore()
const permission = usePermissionStore()
const userStore = useUserStore()
const serviceDialog = ref(null)
const applicationDialog = ref(null)
const managedChannels = new Map([
  ['wecom', { keyPrefix: 'wecomApplication.', dialog: applicationDialog, requiresWebhook: true }],
  ['wecomcs', { keyPrefix: 'wecomcs.', dialog: serviceDialog }]
])
const platformChannelRoutes = new Map([
  ['telegram', '/telegram/account'],
  ['feishu', '/feishu/account']
])
const trackedPlatformCodes = new Set(['telegram', 'feishu', 'wecom', 'wecomcs'])
const { t } = useI18n()
const router = useRouter()
const loading = ref(false)
const saving = ref(false)
const rotatingId = ref(null)
const accounts = ref([])
const autoReplyAgents = ref([])
const leadMiningAgents = ref([])
const profileAgents = ref([])
const employees = ref([])
const filter = reactive({ channel_id: null, keyword: '' })

function mergeOwnerUserIDs(selected) {
  const out = []
  const seen = new Set()
  for (const raw of selected || []) {
    const id = String(raw ?? '').trim()
    if (!id || seen.has(id)) continue
    seen.add(id)
    out.push(id)
  }
  return out
}

async function loadEmployees() {
  try {
    const size = 100
    const owners = []
    for (let page = 1; ; page++) {
      const response = await listSystemUsers({ page, size })
      const { list, total } = response?.data ?? response ?? {}
      if (!Array.isArray(list) || !list.length) break
      owners.push(...list)
      if (!total || page * size >= total) break
    }
    employees.value = owners
  } catch (e) {
    ElMessage.error(e?.message || '加载员工列表失败')
  }
}

const dialogVisible = ref(false)
const editingId = ref(null)
const savedGroupReplyEnabled = ref(false)
const detailReady = ref(true)
let editRevision = 0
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
const replyGrantPlatform = computed(() => catalog.channelById[Number(form.channel_id)]?.code || '')
const form = reactive({
  ...defaultMessagePolicy,
  channel_id: null,
  name: '',
  remark: '',
  self_identify_name: '',
  statusOn: true,
  autoReplyOn: false,
  leadMiningOn: false,
  profileAgentOn: false,
  auto_reply_agent_id: null,
  lead_mining_agent_id: null,
  customer_profile_agent_id: null,
  ownerUserIDs: [],
  dataScope: ''
})

function catalogAccount(row) {
  return catalog.accountById[row.id] || null
}

function managedChannel(row) {
  const channel = catalog.channelById[row.channel_id]
  if (channel) return managedChannels.get(channel.code)
  return [...managedChannels.values()].find(entry => entry.dialog.value?.linkedAccounts.has(row.id))
}

const editingManagedChannel = computed(() => managedChannel({ id: editingId.value, channel_id: form.channel_id }))
const editingPlatformAccount = computed(() => {
  if (!editingId.value) return false
  if (catalog.accountById[editingId.value]?.platform) return true
  return trackedPlatformCodes.has(catalog.channelById[form.channel_id]?.code)
})
const supportsGroupPolicy = computed(() => !editingManagedChannel.value || editingManagedChannel.value.keyPrefix === 'wecomApplication.')

function selectAccountChannel(channelID) {
  if (editingManagedChannel.value || editingPlatformAccount.value) return
  const code = catalog.channelById[channelID]?.code
  const managed = managedChannels.get(code)
  if (!managed) {
    if (platformChannelRoutes.has(code)) {
      form.channel_id = null
      if (editingId.value) return ElMessage.warning(t('channels.platformAccountChannelLocked'))
      if (!permission.isAdmin) return ElMessage.warning(t('channels.platformConfigAdminOnly'))
      dialogVisible.value = false
      ElMessage.info(t('channels.platformConfigRedirect'))
      router?.push(platformChannelRoutes.get(code))
      return
    }
    form.channel_id = channelID
    return
  }
  if (editingId.value) return ElMessage.warning(t(managed.keyPrefix + 'managed'))
  if (!permission.isAdmin) return ElMessage.warning(t(managed.keyPrefix + 'adminOnly'))
  dialogVisible.value = false
  managed.dialog.value.openCreate(form.name)
}

function replyState(row) {
  const managed = managedChannel(row)
  if (!managed) {
    if (!catalog.channelById[row.channel_id]) return 'unknown'
    return accountModuleEnabled(row, 'reply') ? 'enabled' : 'disabled'
  }
  if (!row.private_reply_enabled || !row.auto_reply_agent_id || row.status !== 1) return 'disabled'
  const account = managed.dialog.value?.linkedAccounts.get(row.id)
  if (!account) return 'unknown'
  if (managed.requiresWebhook && !account.webhook_enabled) return 'disabled'
  return account.status === 1 && account.ai_agent_enabled ? 'enabled' : 'disabled'
}

const ownerOptions = computed(() => {
  const employeeIDs = new Set(employees.value.map((employee) => String(employee.id)))
  const options = employees.value.map((employee) => ({
    value: String(employee.id),
    label: `${employee.real_name || employee.username || '员工'}（#${employee.id}）`,
    disabled: false
  }))
  for (const ownerID of mergeOwnerUserIDs(form.ownerUserIDs)) {
    if (!employeeIDs.has(ownerID)) {
      options.push({
        value: ownerID,
        label: t('channels.historicalOwner', { id: ownerID }),
        disabled: true
      })
    }
  }
  return options
})

const crossRefVisible = ref(false)
const crossRefAccount = ref(null)
const crossRefConvId = ref('')
const crossRef = ref(null)

async function loadList() {
  loading.value = true
  try {
    const res = await channelCatalogApi.managedAccounts({
      channel_id: filter.channel_id || undefined,
      keyword: filter.keyword
    })
    accounts.value = (res?.list || res || []).map((account) => ({
      ...account,
      ...messagePolicyFrom(account)
    }))
  } catch (e) {
    ElMessage.error('加载渠道账号失败：' + (e.message || '未知错误'))
  } finally {
    loading.value = false
  }
}

function resetFilter() {
  filter.channel_id = null
  filter.keyword = ''
  loadList()
}

function resetForm() {
  Object.assign(form, {
    ...defaultMessagePolicy,
    channel_id: null, name: '', remark: '', self_identify_name: '',
    statusOn: true, autoReplyOn: false, leadMiningOn: false, profileAgentOn: false,
    auto_reply_agent_id: null, lead_mining_agent_id: null, customer_profile_agent_id: null,
    ownerUserIDs: [], dataScope: ''
  })
}

function openCreate() {
  editRevision += 1
  detailReady.value = true
  editingId.value = null
  resetForm()
  dialogVisible.value = true
}

function fillAccountForm(row) {
  Object.assign(form, {
    ...messagePolicyFrom(row),
    channel_id: row.channel_id,
    name: row.name || '',
    remark: row.remark || '',
    self_identify_name: row.self_identify_name || '',
    statusOn: row.status === 1,
    autoReplyOn: !!row.auto_reply_agent_id,
    leadMiningOn: !!row.lead_mining_agent_id,
    profileAgentOn: !!row.customer_profile_agent_id,
    auto_reply_agent_id: row.auto_reply_agent_id || null,
    lead_mining_agent_id: row.lead_mining_agent_id || null,
    customer_profile_agent_id: row.customer_profile_agent_id || null,
    ownerUserIDs: (row.owner_user_ids || []).map(String), dataScope: row.data_scope || ''
  })
  savedGroupReplyEnabled.value = !!row.group_reply_enabled
  if (editingManagedChannel.value && !supportsGroupPolicy.value) {
    form.group_reply_enabled = false
    form.group_lead_enabled = false
    form.group_profile_enabled = false
  }
}

async function openEdit(row) {
  const revision = ++editRevision
  detailReady.value = false
  editingId.value = row.id
  fillAccountForm(row)
  dialogVisible.value = true
  try {
    const detail = await channelAccountApi.getAccount(row.id)
    if (revision !== editRevision || !dialogVisible.value) return
    if (!detail || (detail.id != null && detail.id !== row.id)) throw new Error(t('wecomcs.missingLink'))
    fillAccountForm({ ...row, ...detail })
    detailReady.value = true
  } catch (e) {
    if (revision !== editRevision || !dialogVisible.value) return
    ElMessage.warning('加载账号完整信息失败：' + (e.message || '未知错误'))
  }
}

function messagePolicyFrom(account) {
  return Object.fromEntries(Object.entries(defaultMessagePolicy).map(([key, fallback]) => [key, account[key] ?? fallback]))
}

function accountModuleEnabled(account, kind) {
  const bindings = {
    reply: account.auto_reply_agent_id,
    lead: account.lead_mining_agent_id,
    profile: account.customer_profile_agent_id
  }
  return account.status === 1 && !!bindings[kind] && !!(account[`group_${kind}_enabled`] || account[`private_${kind}_enabled`])
}

function onAutoReplyToggle(on) {
  if (!on) form.auto_reply_agent_id = null
}

function onLeadMiningToggle(on) {
  if (!on) form.lead_mining_agent_id = null
}

function onProfileToggle(on) {
  if (!on) form.customer_profile_agent_id = null
}

async function onSave() {
  if (!detailReady.value || saving.value) return
  if (!form.channel_id || !form.name) {
    ElMessage.warning('渠道与账号名称必填')
    return
  }
  if (!editingId.value && trackedPlatformCodes.has(catalog.channelById[form.channel_id]?.code)) {
    ElMessage.warning(t('channels.platformConfigRedirect'))
    return
  }
  if (!editingManagedChannel.value && !form.self_identify_name.trim()) {
    ElMessage.warning(t('channels.senderNameMarkRequired'))
    return
  }
  const agentBindings = [
    { kind: 'reply', enabled: form.autoReplyOn, agentId: form.auto_reply_agent_id, options: autoReplyAgents.value },
    { kind: 'lead', enabled: form.leadMiningOn, agentId: form.lead_mining_agent_id, options: leadMiningAgents.value },
    { kind: 'profile', enabled: form.profileAgentOn, agentId: form.customer_profile_agent_id, options: profileAgents.value }
  ]
  if (agentBindings.some(({ kind, enabled, agentId, options }) => {
    if (!enabled) return form[`group_${kind}_enabled`] || form[`private_${kind}_enabled`]
    return !agentId || !options.some(agent => String(agent.id) === String(agentId))
  })) {
    ElMessage.warning(t('请选择智能体'))
    return
  }
  saving.value = true
  const payload = {
    ...messagePolicyFrom(form),
    channel_id: form.channel_id,
    name: form.name,
    remark: form.remark,
    self_identify_name: form.self_identify_name,
    status: form.statusOn ? 1 : 0,
    auto_reply_agent_id: form.autoReplyOn ? form.auto_reply_agent_id : null,
    lead_mining_agent_id: form.leadMiningOn ? form.lead_mining_agent_id : null,
    customer_profile_agent_id: form.profileAgentOn ? form.customer_profile_agent_id : null,
    owner_user_ids: mergeOwnerUserIDs(form.ownerUserIDs),
    data_scope: form.dataScope || ''
  }
  try {
    if (editingId.value) {
      await channelAccountApi.updateAccount(editingId.value, payload)
    } else {
      await channelAccountApi.createAccount(payload)
    }
    ElMessage.success('保存成功')
    dialogVisible.value = false
    await refreshAccounts()
  } catch (e) {
    ElMessage.error('保存失败：' + (e.message || '未知错误'))
  } finally {
    saving.value = false
  }
}

function refreshAccounts() {
  return Promise.all([loadList(), catalog.ensure(true)])
}

async function onToggleStatus(row) {
  const next = row.status === 1 ? 0 : 1
  try {
    await ElMessageBox.confirm(
      `确认${next === 1 ? '启用' : '停用'}账号「${row.name || row.id}」？`,
      '提示',
      { type: 'warning' }
    )
  } catch {
    return
  }
  try {
    await channelCatalogApi.setAccountStatus(row.id, next)
    ElMessage.success(next === 1 ? '已启用' : '已停用')
    await refreshAccounts()
  } catch (e) {
    ElMessage.error('操作失败：' + (e.message || '未知错误'))
  }
}

async function onRotateCode(row) {
  if (rotatingId.value != null) return
  rotatingId.value = row.id
  const managed = managedChannel(row)
  try {
    await ElMessageBox.confirm(
      managed ? t(managed.keyPrefix + 'confirmRotation', { name: row.name }) : `确认重置账号「${row.name}」的识别码？旧码仅在短暂在途窗口内有效。`,
      '提示',
      { type: 'warning' }
    )
    const res = await channelIdentifyCodeApi.rotateForAccount(row.channel_id, row.id)
    const code = res?.code || res?.data?.code || ''
    if (managed) {
      await managed.dialog.value?.refresh()
      ElMessage.success(t(managed.keyPrefix + 'rotated'))
    } else {
      ElMessage.success(code ? `已重置，新识别码：${code}` : '已重置识别码')
    }
    await refreshAccounts()
  } catch (e) {
    if (e !== 'cancel' && e !== 'close') ElMessage.error('重置失败：' + (e.message || '未知错误'))
  } finally {
    rotatingId.value = null
  }
}

async function onDelete(row) {
  try {
    await ElMessageBox.confirm(`确认删除渠道账号「${row.name}」？`, '提示', { type: 'warning' })
    await channelAccountApi.deleteAccount(row.id)
    ElMessage.success('删除成功')
    await refreshAccounts()
  } catch (e) {
    if (e !== 'cancel') ElMessage.error('删除失败：' + (e.message || '未知错误'))
  }
}

function openCrossRef(row) {
  crossRefAccount.value = row
  crossRefConvId.value = ''
  crossRef.value = null
  crossRefVisible.value = true
}

async function loadCrossRef() {
  if (!crossRefConvId.value) {
    ElMessage.warning('请输入会话ID')
    return
  }
  try {
    const res = await channelAccountApi.conversationContext({
      channel_account_id: crossRefAccount.value?.id,
      conversation_id: crossRefConvId.value
    })
    crossRef.value = res?.data || res || null
  } catch (e) {
    ElMessage.error('加载交叉引用失败：' + (e.message || '未知错误'))
  }
}

async function loadAgentOptions(request, options, filterAgents, errorKey) {
  try {
    const response = await request()
    options.value = filterAgents(response?.list || response || [])
  } catch {
    ElMessage.warning(t(errorKey))
  }
}

onMounted(() => {
  catalog.ensure()
  loadList()
  loadEmployees()
  loadAgentOptions(() => listAgents({}), autoReplyAgents, filterReplyAiAgents, 'navigationGuide.pages.channelAccount.replyLoadFailed')
  loadAgentOptions(() => channelAccountApi.listLeadMiningAgents(), leadMiningAgents,
    agents => agents.filter(agent => agent.agent_type === 'lead_mining'), 'navigationGuide.pages.channelAccount.leadLoadFailed')
  loadAgentOptions(() => customerProfileAgentApi.listAgents({}), profileAgents,
    agents => agents.filter(agent => agent.agent_type === 'customer_profile'), 'navigationGuide.pages.channelAccount.profileLoadFailed')
})
</script>

<style scoped>
.card-header { display: flex; justify-content: space-between; align-items: center; flex-wrap: wrap; gap: 8px; }
.account-actions { display: flex; flex-wrap: wrap; gap: 8px; }
.account-actions .el-button { margin: 0; }
.hint { margin-left: 12px; color: #909399; font-size: 12px; }
.note-list { display: flex; flex-wrap: wrap; gap: 6px; min-height: 24px; }
.platform-status { margin-left: 6px; }
</style>
