<template>
  <div class="channel-manage">
    <el-card
      shadow="never"
      class="edition-control"
      data-testid="edition-control"
    >
      <template #header>
        <div class="card-header">
          <span>渠道控制</span>
          <el-tag
            :type="editionState.source === 'local' ? 'success' : 'info'"
            data-testid="edition-source"
          >
            来源：{{ editionSourceLabel }}
          </el-tag>
        </div>
      </template>
      <p class="edition-hint">
        开源版仅开放公开支持的渠道；定制版开放全部渠道。版本类型只在此处控制，其他页面不再提供入口。
      </p>
      <div class="edition-row">
        <el-radio-group
          :model-value="editionState.effective"
          :disabled="!canEditEdition || editionSaving"
          data-testid="edition-switch"
          @change="changeEdition"
        >
          <el-radio-button value="opensource">
            开源版
          </el-radio-button>
          <el-radio-button value="custom">
            定制版
          </el-radio-button>
        </el-radio-group>
        <el-button
          v-if="editionState.has_local"
          :disabled="!canEditEdition || editionSaving"
          data-testid="edition-reset"
          @click="resetEdition"
        >
          跟随平台默认
        </el-button>
        <span
          class="edition-current"
          data-testid="edition-current"
        >
          当前生效：{{ editionLabel(editionState.effective) }}（来源：{{ editionSourceLabel }}）
        </span>
        <span
          v-if="editionState.has_local"
          class="edition-platform"
          data-testid="edition-platform"
        >
          平台默认：{{ editionLabel(editionState.heartbeat) }}{{ editionState.heartbeat_confirmed ? '' : '（心跳未确认）' }}
        </span>
      </div>
      <p
        v-if="!canEditEdition"
        class="edition-readonly"
      >
        仅管理员可修改版本类型。
      </p>
    </el-card>

    <el-card
      shadow="never"
      data-testid="channel-catalog-card"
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
import channelAccountApi from '@/api/channelAccount.js'
import channelEditionApi from '@/api/channelEdition.js'
import { useChannelCatalogStore } from '@/stores/channelCatalog'
import { usePermissionStore } from '@/stores/permission'
import { isLegacyConnectionService } from '@/constants/channel'

const catalog = useChannelCatalogStore()
const permission = usePermissionStore()
const loading = ref(false)
const togglingId = ref(null)
const rows = ref([])
const platformRows = computed(() => rows.value.filter(row => !isLegacyConnectionService(row.code)))
const serviceBindings = computed(() => rows.value.filter(row => isLegacyConnectionService(row.code)))
const filter = reactive({ keyword: '' })

const canEditEdition = computed(() => permission.isAdmin)
const editionSaving = ref(false)
const editionState = reactive({
  effective: '',
  source: 'default',
  has_local: false,
  heartbeat: '',
  heartbeat_confirmed: false
})
const editionSourceLabel = computed(() => ({
  local: '本地设置',
  heartbeat: '平台心跳',
  default: '默认配置'
}[editionState.source] || '默认配置'))
function editionLabel(value) {
  return value === 'custom' ? '定制版' : '开源版'
}
function applyEdition(res) {
  if (!res) return
  editionState.effective = res.effective || ''
  editionState.source = res.source || 'default'
  editionState.has_local = !!res.has_local
  editionState.heartbeat = res.heartbeat || ''
  editionState.heartbeat_confirmed = !!res.heartbeat_confirmed
}
async function loadEdition() {
  try {
    applyEdition(await channelEditionApi.get())
  } catch (e) {
    ElMessage.error('加载渠道控制失败：' + (e.message || '未知错误'))
  }
}
async function reloadChannels() {
  await catalog.ensure(true)
  await loadList()
}
async function changeEdition(value) {
  if (!canEditEdition.value || editionSaving.value || value === editionState.effective) return
  editionSaving.value = true
  try {
    applyEdition(await channelEditionApi.update(value))
    ElMessage.success('版本类型已保存')
    await reloadChannels()
  } catch (e) {
    ElMessage.error('保存版本类型失败：' + (e.message || '未知错误'))
  } finally {
    editionSaving.value = false
  }
}
async function resetEdition() {
  if (!canEditEdition.value || editionSaving.value) return
  editionSaving.value = true
  try {
    applyEdition(await channelEditionApi.reset())
    ElMessage.success('已跟随平台默认')
    await reloadChannels()
  } catch (e) {
    ElMessage.error('恢复版本类型失败：' + (e.message || '未知错误'))
  } finally {
    editionSaving.value = false
  }
}

async function loadList() {
  loading.value = true
  try {
    const res = await channelAccountApi.listChannels({ keyword: filter.keyword })
    rows.value = res?.list || res || []
  } catch (e) {
    ElMessage.error('加载渠道失败：' + (e.message || '未知错误'))
  } finally {
    loading.value = false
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
  await Promise.all([catalog.ensure(), loadEdition()])
  await loadList()
})
</script>

<style scoped>
.card-header { display: flex; justify-content: space-between; align-items: center; }
.edition-control { margin-bottom: 16px; }
.edition-hint { margin: 0 0 12px; line-height: 1.6; color: var(--el-text-color-secondary); }
.edition-row { display: flex; flex-wrap: wrap; align-items: center; gap: 12px; }
.edition-current { color: var(--el-text-color-regular); }
.edition-platform { color: var(--el-text-color-secondary); }
.edition-readonly { margin: 8px 0 0; color: var(--el-text-color-secondary); }
.service-bindings { margin-top: 24px; }
.service-bindings h2 { margin: 0 0 8px; font-size: 16px; }
.service-bindings p { color: var(--el-text-color-secondary); line-height: 1.6; }
.service-bindings ul { margin: 0; padding: 0; list-style: none; }
.service-bindings li { display: flex; flex-wrap: wrap; align-items: center; gap: 12px; padding: 8px 0; }
.service-bindings li span { color: var(--el-text-color-secondary); }
</style>
