<template>
  <div class="channel-manage">
    <el-card
      shadow="never"
      data-testid="channel-catalog"
    >
      <template #header>
        <div class="card-header">
          <span>{{ $t('channels.catalog') }}</span>
          <el-alert
            type="info"
            :closable="false"
            :title="$t('channels.groupsHint')"
          />
          <el-button
            v-if="userStore.isAdmin"
            type="primary"
            size="small"
            data-testid="channel-group-create"
            @click="openCreate"
          >
            {{ $t('channels.createGroup') }}
          </el-button>
        </div>
      </template>

      <el-form
        :inline="true"
        :model="filter"
        size="small"
      >
        <el-form-item label="关键字">
          <el-input
            v-model="filter.keyword"
            placeholder="分组编码/名称"
            clearable
            style="width: 200px"
            @clear="loadList"
            @keyup.enter="loadList"
          />
        </el-form-item>
        <el-form-item>
          <el-button @click="loadList">
            查询
          </el-button>
          <el-button @click="resetFilter">
            重置
          </el-button>
        </el-form-item>
      </el-form>

      <el-table
        v-loading="loading"
        :data="rows"
        :empty-text="listFailed ? '渠道分组加载失败，请重新查询' : undefined"
        size="small"
        border
        stripe
      >
        <el-table-column
          prop="group_code"
          label="分组编码"
          min-width="140"
        />
        <el-table-column
          prop="name"
          :label="$t('channels.groupName')"
          min-width="160"
          show-overflow-tooltip
        />
        <el-table-column
          prop="direction"
          :label="$t('channels.direction')"
          width="110"
        />
        <el-table-column
          prop="outbound_path"
          :label="$t('channels.outboundPath')"
          min-width="140"
        />
        <el-table-column
          label="能力"
          min-width="200"
        >
          <template #default="{ row }">
            <el-tag
              v-for="capability in capabilityKeys(row)"
              :key="capability"
              size="small"
              type="info"
              class="capability-tag"
            >
              {{ capability }}
            </el-tag>
            <span v-if="!capabilityKeys(row).length">-</span>
          </template>
        </el-table-column>
        <el-table-column
          :label="$t('channels.groupTenantEnabled')"
          width="130"
        >
          <template #default="{ row }">
            <el-switch
              :model-value="row.enabled"
              :disabled="!userStore.isAdmin || savingCode === row.group_code"
              :data-testid="`channel-group-enabled-${row.group_code}`"
              @change="value => toggleTenantEnabled(row, value)"
            />
          </template>
        </el-table-column>
        <el-table-column
          label="状态"
          width="110"
        >
          <template #default="{ row }">
            <el-tag :type="row.enabled ? 'success' : 'info'">
              {{ row.enabled ? '启用' : '停用' }}
            </el-tag>
            <el-tag
              v-if="row.experimental"
              type="warning"
              class="experimental-tag"
            >
              实验
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          prop="remark"
          label="备注"
          min-width="160"
          show-overflow-tooltip
        />
        <el-table-column
          v-if="userStore.isAdmin"
          :label="$t('channels.groupActions')"
          width="150"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              size="small"
              :data-testid="`channel-group-edit-${row.group_code}`"
              @click="openEdit(row)"
            >
              {{ $t('channels.editGroup') }}
            </el-button>
            <el-button
              link
              type="danger"
              size="small"
              :data-testid="`channel-group-delete-${row.group_code}`"
              @click="deleteGroup(row)"
            >
              {{ $t('channels.deleteGroup') }}
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-dialog
      v-model="dialogVisible"
      :title="editingCode ? $t('channels.editGroup') : $t('channels.createGroup')"
      width="560px"
      data-testid="channel-group-dialog"
    >
      <el-form
        :model="form"
        label-width="110px"
        size="small"
      >
        <el-form-item :label="$t('channels.groupCode')">
          <el-input
            v-model="form.group_code"
            :disabled="!!editingCode"
            data-testid="channel-group-code"
          />
        </el-form-item>
        <el-form-item :label="$t('channels.groupName')">
          <el-input
            v-model="form.name"
            data-testid="channel-group-name"
          />
        </el-form-item>
        <el-form-item :label="$t('channels.direction')">
          <el-select
            v-model="form.direction"
            data-testid="channel-group-direction"
          >
            <el-option
              v-for="option in directionOptions"
              :key="option"
              :label="option"
              :value="option"
            />
          </el-select>
        </el-form-item>
        <el-form-item :label="$t('channels.outboundPath')">
          <el-select
            v-model="form.outbound_path"
            data-testid="channel-group-outbound-path"
          >
            <el-option
              v-for="option in outboundPathOptions"
              :key="option"
              :label="option"
              :value="option"
            />
          </el-select>
        </el-form-item>
        <el-form-item :label="$t('channels.mineMode')">
          <el-select
            v-model="form.mine_mode"
            data-testid="channel-group-mine-mode"
          >
            <el-option
              v-for="option in mineModeOptions"
              :key="option"
              :label="option"
              :value="option"
            />
          </el-select>
        </el-form-item>
        <el-form-item :label="$t('channels.transports')">
          <el-select
            v-model="form.transports"
            multiple
            data-testid="channel-group-transports"
          >
            <el-option
              v-for="option in transportOptions"
              :key="option"
              :label="option"
              :value="option"
            />
          </el-select>
        </el-form-item>
        <el-form-item :label="$t('channels.capabilities')">
          <el-input
            v-model="form.capabilitiesText"
            type="textarea"
            :rows="4"
            :placeholder="$t('channels.capabilitiesJsonHint')"
            data-testid="channel-group-capabilities"
          />
        </el-form-item>
        <el-form-item :label="$t('channels.experimental')">
          <el-switch
            v-model="form.experimental"
            data-testid="channel-group-experimental"
          />
        </el-form-item>
        <el-form-item :label="$t('channels.enabled')">
          <el-switch
            v-model="form.enabled"
            data-testid="channel-group-form-enabled"
          />
        </el-form-item>
        <el-form-item :label="$t('channels.sortOrder')">
          <el-input-number
            v-model="form.sort_order"
            :min="0"
            :max="9999"
            data-testid="channel-group-sort-order"
          />
        </el-form-item>
        <el-form-item :label="$t('channels.remark')">
          <el-input
            v-model="form.remark"
            data-testid="channel-group-remark"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">
          {{ $t('取消') }}
        </el-button>
        <el-button
          type="primary"
          :loading="savingGroup"
          data-testid="channel-group-save"
          @click="saveGroup"
        >
          {{ $t('保存') }}
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  listChannelGroups,
  setChannelGroupTenantEnabled,
  createChannelGroup,
  updateChannelGroup,
  deleteChannelGroup
} from '@/api/channelGroup.js'
import { channelGroupCapabilityKeys } from '@/constants/channel'
import { useUserStore } from '@/stores/user'
import { useChannelGroupStore } from '@/stores/channelGroup'
import { useChannelCatalogStore } from '@/stores/channelCatalog'

const { t } = useI18n()
const userStore = useUserStore()
const loading = ref(false)
const listFailed = ref(false)
let latestRequest = 0
const rows = ref([])
const filter = reactive({ keyword: '' })
const dialogVisible = ref(false)
const editingCode = ref('')
const savingCode = ref('')
const savingGroup = ref(false)
const directionOptions = ['inbound', 'outbound', 'both']
const outboundPathOptions = ['bridge_outbox', 'direct_api', 'none']
const mineModeOptions = ['bridge', 'direct', 'none']
const transportOptions = ['http', 'websocket', 'internal']

function emptyForm() {
  return {
    group_code: '',
    name: '',
    direction: 'both',
    outbound_path: 'none',
    mine_mode: 'none',
    transports: ['http'],
    capabilitiesText: '{}',
    experimental: false,
    enabled: true,
    sort_order: 0,
    remark: ''
  }
}

const form = reactive(emptyForm())

function capabilityKeys(group) {
  return channelGroupCapabilityKeys(group)
}

function normalizeList(payload) {
  if (Array.isArray(payload)) return payload
  if (Array.isArray(payload?.list)) return payload.list
  if (Array.isArray(payload?.data?.list)) return payload.data.list
  if (Array.isArray(payload?.data)) return payload.data
  return []
}

async function loadList() {
  const request = ++latestRequest
  loading.value = true
  listFailed.value = false
  try {
    const res = await listChannelGroups({ keyword: filter.keyword })
    if (request !== latestRequest) return
    rows.value = normalizeList(res)
  } catch {
    if (request !== latestRequest) return
    rows.value = []
    listFailed.value = true
  } finally {
    if (request === latestRequest) loading.value = false
  }
}

async function refreshGovernanceViews() {
  const groupStore = useChannelGroupStore()
  const catalogStore = useChannelCatalogStore()
  await Promise.allSettled([
    groupStore.load(true),
    groupStore.loadAll(true),
    catalogStore.load(true),
    catalogStore.loadAllChannels(true)
  ])
}

async function toggleTenantEnabled(row, value) {
  if (!userStore.isAdmin || savingCode.value) return
  savingCode.value = row.group_code
  try {
    await setChannelGroupTenantEnabled(row.group_code, value)
    row.enabled = value
    ElMessage.success(t('channels.groupToggleSuccess'))
    await Promise.allSettled([loadList(), refreshGovernanceViews()])
  } catch {
    ElMessage.error(t('channels.groupToggleFailed'))
  } finally {
    savingCode.value = ''
  }
}

function resetFilter() {
  filter.keyword = ''
  loadList()
}

function openCreate() {
  editingCode.value = ''
  Object.assign(form, emptyForm())
  dialogVisible.value = true
}

function openEdit(row) {
  editingCode.value = row.group_code
  Object.assign(form, emptyForm(), {
    group_code: row.group_code,
    name: row.name || '',
    direction: row.direction || 'both',
    outbound_path: row.outbound_path || 'none',
    mine_mode: row.mine_mode || 'none',
    transports: Array.isArray(row.transports) ? [...row.transports] : [],
    capabilitiesText: JSON.stringify(row.capabilities || {}, null, 2),
    experimental: !!row.experimental,
    enabled: row.enabled !== false,
    sort_order: Number(row.sort_order ?? 0),
    remark: row.remark || ''
  })
  dialogVisible.value = true
}

function parseCapabilities() {
  const raw = String(form.capabilitiesText || '').trim()
  if (!raw) return {}
  try {
    const parsed = JSON.parse(raw)
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return null
    return parsed
  } catch {
    return null
  }
}

async function saveGroup() {
  const capabilities = parseCapabilities()
  if (!capabilities) {
    ElMessage.error(t('channels.capabilitiesInvalid'))
    return
  }
  const payload = {
    group_code: String(form.group_code || '').trim(),
    name: String(form.name || '').trim(),
    direction: form.direction,
    outbound_path: form.outbound_path,
    mine_mode: form.mine_mode,
    transports: form.transports,
    capabilities,
    experimental: !!form.experimental,
    enabled: !!form.enabled,
    sort_order: Number(form.sort_order) || 0,
    remark: form.remark || ''
  }
  if (!payload.group_code || !payload.name) {
    ElMessage.error(t('channels.groupCodeNameRequired'))
    return
  }
  savingGroup.value = true
  try {
    if (editingCode.value) {
      await updateChannelGroup(editingCode.value, payload)
    } else {
      await createChannelGroup(payload)
    }
    dialogVisible.value = false
    ElMessage.success(t('channels.groupSaveSuccess'))
    await Promise.allSettled([loadList(), refreshGovernanceViews()])
  } catch {
    ElMessage.error(t('channels.groupSaveFailed'))
  } finally {
    savingGroup.value = false
  }
}

async function deleteGroup(row) {
  try {
    await ElMessageBox.confirm(t('channels.deleteGroupConfirm', { code: row.group_code }), t('channels.deleteGroup'), {
      type: 'warning'
    })
  } catch {
    return
  }
  try {
    await deleteChannelGroup(row.group_code)
    ElMessage.success(t('channels.groupDeleteSuccess'))
    await Promise.allSettled([loadList(), refreshGovernanceViews()])
  } catch {
    ElMessage.error(t('channels.groupDeleteFailed'))
  }
}

onMounted(loadList)
</script>

<style scoped>
.card-header { display: flex; justify-content: space-between; align-items: center; gap: 12px; }
.capability-tag { margin: 0 6px 6px 0; }
.experimental-tag { margin-left: 6px; }
</style>
