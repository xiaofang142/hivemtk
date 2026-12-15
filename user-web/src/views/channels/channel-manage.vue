<template>
  <div class="channel-manage">
    <el-card
      shadow="never"
      class="edition-control"
      data-testid="channel-edition-control"
    >
      <template #header>
        <div class="card-header">
          <span>{{ $t('channels.editionTitle') }}</span>
          <el-tag
            :type="editionTagType"
            size="small"
            data-testid="edition-source"
          >
            {{ editionLabel }} · {{ editionSourceLabel }}
          </el-tag>
        </div>
      </template>

      <p class="edition-hint">
        {{ $t('channels.editionHint') }}
      </p>

      <div class="edition-row">
        <el-radio-group
          v-model="editionDraft"
          :disabled="!canEditEdition || savingEdition"
          data-testid="channel-edition-radio"
        >
          <el-radio-button value="opensource">
            {{ $t('channels.editionOpensource') }}
          </el-radio-button>
          <el-radio-button value="custom">
            {{ $t('channels.editionCustom') }}
          </el-radio-button>
        </el-radio-group>
        <el-button
          type="primary"
          :loading="savingEdition"
          :disabled="!canEditEdition || editionDraft === edition.effective"
          data-testid="channel-edition-save"
          @click="saveEdition"
        >
          {{ $t('channels.editionSave') }}
        </el-button>
        <el-button
          v-if="hasLocalEdition"
          :disabled="!canEditEdition || savingEdition"
          data-testid="channel-edition-reset"
          @click="resetEdition"
        >
          {{ $t('channels.editionReset') }}
        </el-button>
        <span
          class="edition-source"
          data-testid="edition-current"
        >
          {{ $t('channels.editionCurrentSource') }}{{ editionSourceLabel }}
        </span>
        <span
          v-if="hasLocalEdition"
          class="edition-platform"
          data-testid="edition-platform"
        >
          {{ $t('channels.editionPlatformDefault') }}：{{ heartbeatLabel }}{{ heartbeatConfirmed ? '' : ' (' + $t('channels.editionHeartbeatUnconfirmed') + ')' }}
        </span>
      </div>

      <el-alert
        v-if="edition.effective === 'opensource'"
        type="info"
        :closable="false"
        :title="$t('channels.editionOpensourceHint')"
      />
      <el-alert
        v-if="!canEditEdition"
        type="warning"
        :closable="false"
        :title="$t('channels.editionAdminOnly')"
      />
    </el-card>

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
            :title="$t('channels.toggleOnlyHint')"
          />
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
            placeholder="渠道名称/编码"
            clearable
            style="width: 200px"
            @clear="loadList"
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
        :data="platformRows"
        :empty-text="listFailed ? '渠道加载失败，请重新查询' : undefined"
        size="small"
        border
        stripe
      >
        <el-table-column
          prop="id"
          label="ID"
          width="80"
        />
        <el-table-column
          label="渠道名称"
          min-width="140"
        >
          <template #default="{ row }">
            {{ catalog.channelLabel(row.code) }}
          </template>
        </el-table-column>
        <el-table-column
          prop="code"
          label="编码"
          min-width="140"
        />
        <el-table-column
          label="状态"
          width="100"
        >
          <template #default="{ row }">
            <el-tag :type="row.enabled ? 'success' : 'info'">
              {{ row.enabled ? '启用' : '停用' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="本租户开关"
          width="130"
          align="center"
        >
          <template #default="{ row }">
            <el-switch
              :model-value="!!row.enabled"
              :loading="togglingId === row.id"
              @change="(val) => toggleEnabled(row, val)"
            />
          </template>
        </el-table-column>
        <el-table-column
          prop="remark"
          label="备注"
          min-width="160"
          show-overflow-tooltip
        />
      </el-table>

      <section
        v-if="serviceBindings.length"
        class="service-bindings"
        data-testid="legacy-service-bindings"
      >
        <h2>{{ $t('channels.legacyBindings') }}</h2>
        <p>{{ $t('channels.legacyBindingsHint') }}</p>
        <ul>
          <li
            v-for="binding in serviceBindings"
            :key="binding.id"
          >
            <strong>{{ binding.name }}</strong>
            <span>SageX · QQ / {{ $t('channels.personalWechat') }}</span>
          </li>
        </ul>
      </section>
    </el-card>
  </div>
</template>

<script setup>
import { computed, ref, reactive, onMounted } from 'vue'
import { ElMessage } from 'element-plus'
import { useI18n } from 'vue-i18n'
import channelAccountApi from '@/api/channelAccount.js'
import channelCatalogApi from '@/api/channelCatalog.js'
import { useChannelCatalogStore } from '@/stores/channelCatalog'
import { usePermissionStore } from '@/stores/permission'
import { isLegacyConnectionService } from '@/constants/channel'

const { t } = useI18n()
const catalog = useChannelCatalogStore()
const permission = usePermissionStore()
const loading = ref(false)
const listFailed = ref(false)
let latestRequest = 0
const togglingId = ref(null)
const rows = ref([])
const platformRows = computed(() => rows.value.filter(row => !isLegacyConnectionService(row.code)))
const serviceBindings = computed(() => rows.value.filter(row => isLegacyConnectionService(row.code)))
const filter = reactive({ keyword: '' })

const edition = ref({
  effective: 'opensource',
  source: 'default',
  local: '',
  has_local: false,
  heartbeat: 'opensource',
  heartbeat_confirmed: false
})
const editionDraft = ref('opensource')
const savingEdition = ref(false)
const canEditEdition = computed(() => permission.isAdmin)
const hasLocalEdition = computed(() => !!edition.value.has_local)
const heartbeatConfirmed = computed(() => !!edition.value.heartbeat_confirmed)
const editionLabel = computed(() => edition.value.effective === 'custom' ? t('channels.editionCustom') : t('channels.editionOpensource'))
const heartbeatLabel = computed(() => edition.value.heartbeat === 'custom' ? t('channels.editionCustom') : t('channels.editionOpensource'))
const editionTagType = computed(() => edition.value.effective === 'custom' ? 'success' : 'info')
const editionSourceKeys = new Map([
  ['local', 'channels.editionSource.local'],
  ['tenant', 'channels.editionSource.tenant'],
  ['env', 'channels.editionSource.env'],
  ['heartbeat', 'channels.editionSource.heartbeat'],
  ['default', 'channels.editionSource.default']
])
const editionSourceLabel = computed(() => t(editionSourceKeys.get(edition.value.source) || 'channels.editionSource.default'))

function applyEdition(payload) {
  const p = payload || {}
  const effective = p.effective || p.version_type || 'opensource'
  edition.value = {
    effective,
    source: p.source || 'default',
    local: p.local || '',
    has_local: !!p.has_local,
    heartbeat: p.heartbeat || effective,
    heartbeat_confirmed: !!p.heartbeat_confirmed
  }
  editionDraft.value = effective
}

async function loadEdition() {
  try {
    applyEdition(await channelCatalogApi.getEdition())
  } catch (e) {
    ElMessage.error(t('channels.editionLoadFailed') + (e.message || ''))
  }
}

async function saveEdition() {
  savingEdition.value = true
  try {
    applyEdition(await channelCatalogApi.setEdition(editionDraft.value))
    ElMessage.success(t('channels.editionSaved'))
    await catalog.ensure(true)
    await loadList()
  } catch (e) {
    ElMessage.error(t('channels.editionSaveFailed') + (e.message || ''))
  } finally {
    savingEdition.value = false
  }
}

async function resetEdition() {
  savingEdition.value = true
  try {
    applyEdition(await channelCatalogApi.resetEdition())
    ElMessage.success(t('channels.editionResetDone'))
    await catalog.ensure(true)
    await loadList()
  } catch (e) {
    ElMessage.error(t('channels.editionResetFailed') + (e.message || ''))
  } finally {
    savingEdition.value = false
  }
}

async function loadList() {
  const request = ++latestRequest
  loading.value = true
  listFailed.value = false
  try {
    const res = await channelAccountApi.listChannels({ keyword: filter.keyword })
    if (request !== latestRequest) return
    rows.value = Array.isArray(res?.list) ? res.list : Array.isArray(res) ? res : []
  } catch {
    if (request !== latestRequest) return
    rows.value = []
    listFailed.value = true
  } finally {
    if (request === latestRequest) loading.value = false
  }
}

function resetFilter() {
  filter.keyword = ''
  loadList()
}

async function toggleEnabled(row, enabled) {
  togglingId.value = row.id
  try {
    await catalog.setTenantEnabled(row.id, !!enabled)
    ElMessage.success(enabled ? '已启用' : '已停用')
    await loadList()
  } catch (e) {
    ElMessage.error('操作失败：' + (e.message || '未知错误'))
  } finally {
    togglingId.value = null
  }
}

onMounted(async () => {
  await catalog.ensure()
  await Promise.all([loadEdition(), loadList()])
})
</script>

<style scoped>
.card-header { display: flex; justify-content: space-between; align-items: center; }
.edition-control { margin-bottom: 16px; }
.edition-row { display: flex; flex-wrap: wrap; align-items: center; gap: 12px; }
.edition-source { color: var(--el-text-color-secondary); font-size: 13px; }
.edition-hint { margin: 12px 0; color: var(--el-text-color-secondary); line-height: 1.6; }
.edition-control :deep(.el-alert) { margin-top: 8px; }
.service-bindings { margin-top: 24px; }
.service-bindings h2 { margin: 0 0 8px; font-size: 16px; }
.service-bindings p { color: var(--el-text-color-secondary); line-height: 1.6; }
.service-bindings ul { margin: 0; padding: 0; list-style: none; }
.service-bindings li { display: flex; flex-wrap: wrap; align-items: center; gap: 12px; padding: 8px 0; }
.service-bindings li span { color: var(--el-text-color-secondary); }
</style>
