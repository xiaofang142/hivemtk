<template>
  <div class="clue-list-page">
    <el-card
      class="header-card"
      shadow="never"
    >
      <div class="page-header">
        <div class="header-text">
          <h2>{{ $t('线索列表') }}</h2>
          <p class="subtitle">
            多渠道线索统一管理：导入、筛选、分配、跟进与转化分析
          </p>
        </div>
        <div class="header-actions">
          <el-button @click="fetchCluelist">
            <el-icon><Refresh /></el-icon>
            {{ $t('刷新') }}
          </el-button>
          <el-button
            type="primary"
            @click="openImportDialog"
          >
            <el-icon><Upload /></el-icon>
            {{ $t('导入线索') }}
          </el-button>
        </div>
      </div>
    </el-card>

    
    <el-row
      :gutter="16"
      class="stats-row"
    >
      <el-col
        :xs="12"
        :sm="6"
      >
        <el-card
          class="stat-card"
          shadow="never"
        >
          <div class="stat-label">
            线索总数
          </div>
          <div class="stat-value">
            {{ stats.total || cluetotal || 0 }}
          </div>
        </el-card>
      </el-col>
      <el-col
        :xs="12"
        :sm="6"
      >
        <el-card
          class="stat-card"
          shadow="never"
        >
          <div class="stat-label">
            已验证
          </div>
          <div
            class="stat-value"
            style="color: #10B981"
          >
            {{ stats.verified || 0 }}
          </div>
        </el-card>
      </el-col>
      <el-col
        :xs="12"
        :sm="6"
      >
        <el-card
          class="stat-card"
          shadow="never"
        >
          <div class="stat-label">
            未验证
          </div>
          <div
            class="stat-value"
            style="color: #F59E0B"
          >
            {{ stats.unverified || 0 }}
          </div>
        </el-card>
      </el-col>
      <el-col
        :xs="12"
        :sm="6"
      >
        <el-card
          class="stat-card"
          shadow="never"
        >
          <div class="stat-label">
            今日新增
          </div>
          <div
            class="stat-value"
            style="color: #4F46E5"
          >
            {{ stats.today || 0 }}
          </div>
        </el-card>
      </el-col>
    </el-row>

    
    <el-card
      class="filter-card"
      shadow="never"
    >
      <el-form
        :inline="true"
        :model="filterForm"
        class="filter-form"
      >
        <el-form-item label="关键字">
          <el-input
            v-model="filterForm.keyword"
            placeholder="名称 / 账号 / 城市 / 地址"
            clearable
            style="width: 240px"
            @keyup.enter="handleSearch"
          />
        </el-form-item>
        <el-form-item label="线索类型">
          <el-select
            v-model="filterForm.type"
            placeholder="全部类型"
            clearable
            style="width: 160px"
          >
            <el-option
              v-for="t in clueTypeMap"
              :key="t.value"
              :label="t.label"
              :value="String(t.value)"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="验证状态">
          <el-select
            v-model="filterForm.verified"
            placeholder="全部"
            clearable
            style="width: 140px"
          >
            <el-option
              label="已验证"
              :value="1"
            />
            <el-option
              label="未验证"
              :value="0"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="线索角色">
          <el-select
            v-model="filterForm.lead_role"
            placeholder="全部"
            clearable
            style="width: 140px"
          >
            <el-option
              label="需求方"
              value="demand"
            />
            <el-option
              label="供货方"
              value="supply"
            />
            <el-option
              label="资源方/上下游"
              value="resource"
            />
            <el-option
              label="中介"
              value="broker"
            />
            <el-option
              label="未知"
              value="unknown"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="状态">
          <el-select
            v-model="filterForm.status"
            placeholder="全部"
            clearable
            style="width: 130px"
          >
            <el-option
              v-for="s in ['candidate','new','notified','following','converted','ignored','invalid']"
              :key="s"
              :label="statusLabel(s)"
              :value="s"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="时间">
          <el-date-picker
            v-model="dateRange"
            type="daterange"
            range-separator="至"
            start-placeholder="开始"
            end-placeholder="结束"
            value-format="YYYY-MM-DD"
            style="width: 280px"
          />
        </el-form-item>
        <el-form-item>
          <el-button
            type="primary"
            @click="handleSearch"
          >
            <el-icon><Search /></el-icon>搜索
          </el-button>
          <el-button @click="resetSearch">
            <el-icon><RefreshRight /></el-icon>重置
          </el-button>
        </el-form-item>
      </el-form>
    </el-card>

    
    <el-card
      class="table-card"
      shadow="never"
    >
      <el-table
        v-loading="loading"
        :data="cluelist"
        stripe
        :empty-text="$t('暂无线索数据')"
      >
        <el-table-column
          prop="id"
          label="ID"
          width="80"
        />
        <el-table-column
          label="客户"
          min-width="160"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            <div>{{ row.customer_name || '未关联客户' }}</div>
            <div class="cell-sub">
              {{ row.customer_id ? `客户ID ${row.customer_id}` : (row.one_id ? `OneID ${row.one_id}` : '') }}
            </div>
          </template>
        </el-table-column>
        <el-table-column
          prop="name"
          label="线索名称"
          min-width="150"
          show-overflow-tooltip
        />
        <el-table-column
          label="线索来源"
          min-width="190"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            <div>{{ catalog.channelLabel(row.source_channel) || row.source_channel || '—' }}</div>
            <div class="cell-sub">
              {{ catalog.accountLabel(row.source_account_id) || '—' }}
              <el-tag
                size="small"
                :type="row.is_group ? 'warning' : 'info'"
                class="cell-tag"
              >
                {{ row.is_group ? '群聊' : '单聊' }}
              </el-tag>
            </div>
          </template>
        </el-table-column>
        <el-table-column
          label="线索关键词"
          min-width="200"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            <template v-if="row.matched_keywords && row.matched_keywords.length">
              <el-tag
                v-for="word in row.matched_keywords"
                :key="word"
                size="small"
                type="info"
                class="cell-tag"
              >
                {{ word }}
              </el-tag>
            </template>
            <span v-else>—</span>
          </template>
        </el-table-column>
        <el-table-column
          label="判断依据"
          min-width="280"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            <div>{{ row.evidence_summary || row.summary || '—' }}</div>
            <div
              v-if="row.intent_score"
              class="cell-sub"
            >
              意向分 {{ row.intent_score }}
            </div>
          </template>
        </el-table-column>
        <el-table-column
          label="线索类型"
          min-width="170"
        >
          <template #default="{ row }">
            <el-tag size="small">
              {{ getClueType(row.type) }}
            </el-tag>
            <el-tag
              size="small"
              :type="leadRoleTag(row.lead_role)"
              class="cell-tag"
            >
              {{ leadRoleLabel(row.lead_role) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="状态"
          min-width="100"
        >
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="row.status === 'candidate' ? 'warning' : 'info'"
            >
              {{ statusLabel(row.status) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="验证状态"
          min-width="100"
          align="center"
        >
          <template #default="{ row }">
            <el-tag
              :type="row.is_verify >= 1 ? 'success' : 'info'"
              size="small"
            >
              {{ row.is_verify >= 1 ? '已验证' : '未验证' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          prop="create_time"
          label="发现时间"
          min-width="170"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            {{ formatTime(row.create_time) }}
          </template>
        </el-table-column>
        <el-table-column
          prop="owner_account"
          label="跟进人"
          min-width="120"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            {{ row.owner_account || '-' }}
          </template>
        </el-table-column>
        <el-table-column
          label="操作"
          min-width="200"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              size="small"
              @click="viewClue(row)"
            >
              查看
            </el-button>
            <el-button
              link
              type="primary"
              size="small"
              @click="assignClue(row)"
            >
              分配
            </el-button>
            <el-button
              link
              type="warning"
              size="small"
              @click="editClue(row)"
            >
              编辑
            </el-button>
            <el-button
              link
              type="danger"
              size="small"
              @click="deleteClue(row)"
            >
              删除
            </el-button>
          </template>
        </el-table-column>
      </el-table>

      <div class="pagination-container">
        <el-pagination
          :current-page="cluepage"
          :page-size="cluelimit"
          :page-sizes="[10, 20, 50, 100]"
          :total="cluetotal"
          layout="total, sizes, prev, pager, next, jumper"
          @size-change="handleSizeChange"
          @current-change="handlePageChange"
        />
      </div>
    </el-card>

    
    <el-dialog
      v-model="importDialogVisible"
      :title="$t('导入线索')"
      width="600px"
    >
      <el-form
        ref="importFormRef"
        :model="importForm"
        label-width="80px"
      >
        <el-form-item
          :label="$t('线索类型')"
          prop="type"
        >
          <el-select
            v-model="importForm.type"
            :placeholder="$t('请选择线索类型')"
            value-key="value"
            style="width: 100%"
            @change="handleTypeChange"
          >
            <el-option
              v-for="item in clueTypeMap"
              :key="String(item.value)"
              :label="item.label"
              :value="String(item.value)"
            />
          </el-select>
        </el-form-item>
        <el-form-item
          :label="$t('线索内容')"
          prop="content"
        >
          <el-input
            v-model="importForm.content"
            type="textarea"
            :placeholder="$t('请输入多行线索，每行一条，使用逗号分隔名称、账号、城市和地址（例如：张三,123456,北京,海淀区）')"
            :rows="10"
            class="import-textarea"
            @input="handleTextareaInput"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="importDialogVisible = false">
          {{ $t('取消') }}
        </el-button>
        <el-button
          type="primary"
          @click="submitImport"
        >
          {{ $t('导入') }}
        </el-button>
      </template>
    </el-dialog>

    
    <el-dialog
      v-model="detailVisible"
      title="线索详情"
      width="640px"
    >
      <el-descriptions
        v-if="current"
        :column="2"
        border
      >
        <el-descriptions-item label="ID">
          {{ current.id }}
        </el-descriptions-item>
        <el-descriptions-item label="名称">
          {{ current.name }}
        </el-descriptions-item>
        <el-descriptions-item label="账号">
          {{ current.account }}
        </el-descriptions-item>
        <el-descriptions-item label="类型">
          {{ getClueType(current.type) }}
        </el-descriptions-item>
        <el-descriptions-item label="城市">
          {{ current.city || '-' }}
        </el-descriptions-item>
        <el-descriptions-item label="地址">
          {{ current.address || '-' }}
        </el-descriptions-item>
        <el-descriptions-item label="来源">
          {{ catalog.channelLabel(current.source_id) || current.source_id || '-' }}
        </el-descriptions-item>
        <el-descriptions-item label="验证">
          {{ current.is_verify >= 1 ? '已验证' : '未验证' }}
        </el-descriptions-item>
        <el-descriptions-item label="创建时间">
          {{ formatTime(current.create_time) }}
        </el-descriptions-item>
        <el-descriptions-item label="最后跟进">
          {{ formatTime(current.updated_at) }}
        </el-descriptions-item>
        <el-descriptions-item label="跟进人">
          {{ current.owner_account || '-' }}
        </el-descriptions-item>
      </el-descriptions>
    </el-dialog>

    <el-dialog
      v-model="editVisible"
      :title="$t('编辑线索')"
      width="520px"
      :close-on-click-modal="!editSaving"
    >
      <el-form
        :model="editForm"
        label-width="90px"
      >
        <el-form-item
          :label="$t('名称')"
          required
        >
          <el-input v-model="editForm.name" />
        </el-form-item>
        <el-form-item :label="$t('城市')">
          <el-input v-model="editForm.city" />
        </el-form-item>
        <el-form-item :label="$t('地址')">
          <el-input v-model="editForm.address" />
        </el-form-item>
        <el-form-item :label="$t('描述')">
          <el-input
            v-model="editForm.desc"
            type="textarea"
            :rows="3"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button
          :disabled="editSaving"
          @click="editVisible = false"
        >
          {{ $t('取消') }}
        </el-button>
        <el-button
          type="primary"
          :loading="editSaving"
          @click="submitEdit"
        >
          {{ $t('保存') }}
        </el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="assignVisible"
      :title="$t('分配线索')"
      width="480px"
      :close-on-click-modal="!assignSaving"
    >
      <el-form
        :model="assignForm"
        label-width="110px"
      >
        <el-form-item :label="$t('线索')">
          <span>{{ assignForm.name || assignForm.id }}</span>
        </el-form-item>
        <el-form-item
          :label="$t('跟进人账号')"
          required
        >
          <el-input
            v-model="assignForm.owner_account"
            :placeholder="$t('跟进人账号')"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button
          :disabled="assignSaving"
          @click="assignVisible = false"
        >
          {{ $t('取消') }}
        </el-button>
        <el-button
          type="primary"
          :loading="assignSaving"
          @click="submitAssign"
        >
          {{ $t('确认分配') }}
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import i18n from '@/i18n'
import { isUserReportedError } from '@/utils/errorReporting'

import { ref, reactive, onMounted } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Search, Refresh, RefreshRight, Upload } from '@element-plus/icons-vue'
import { clueApi } from '@/api/clue'
import { useChannelCatalogStore } from '@/stores/channelCatalog'

const catalog = useChannelCatalogStore()
import { getClueTypeLabel, CLUE_TYPE_OPTIONS } from '@/constants/cardPlatform';

const cluelist = ref([]);
const cluetotal = ref(0)
const cluepage = ref(1)
const cluelimit = ref(10)
const loading = ref(false)
const clueTypeMap = ref(CLUE_TYPE_OPTIONS.slice())
const stats = ref({ total: 0, verified: 0, unverified: 0, today: 0 })

const filterForm = reactive({
  keyword: '',
  type: '',
  verified: '',
  lead_role: '',
  status: ''
});
const dateRange = ref([])

const getClueType = (type) => getClueTypeLabel(type)
const leadRoleLabel = (v) => ({ demand: '需求方', supply: '供货方', resource: '资源方/上下游', broker: '中介', unknown: '未知' })[v] || v || '未知'
const leadRoleTag = (v) => ({ demand: 'danger', supply: 'success', resource: 'warning', broker: '', unknown: 'info' })[v] || 'info'
// D11 待审队列：candidate 线索不触发外部通知，人工确认或高分自动转正。
const statusLabel = (v) => ({ candidate: '待审', new: '新线索', notified: '已通知', following: '跟进中', converted: '已转化', ignored: '已忽略', invalid: '无效' })[v] || v || '-'

const handlePageChange = (val) => {
  if (cluepage.value === val) return
  cluepage.value = val
  fetchCluelist()
}

const handleSizeChange = (val) => {
  cluelimit.value = val
  cluepage.value = 1
  fetchCluelist()
}

// 筛选必须下推到后端：客户端只能过滤已经加载的那一页，
// 选中库里真有 29 条的类型也会显示「暂无线索数据」。
const buildFilterQuery = () => {
  const q = {}
  const kw = (filterForm.keyword || '').trim()
  if (kw) q.keyword = kw
  if (filterForm.type !== '' && filterForm.type !== null) q.type = filterForm.type
  if (filterForm.verified !== '' && filterForm.verified !== null) q.is_verify = filterForm.verified
  if (filterForm.lead_role) q.lead_role = filterForm.lead_role
  if (filterForm.status) q.status = filterForm.status
  if (Array.isArray(dateRange.value) && dateRange.value.length === 2) {
    const [s, e] = dateRange.value
    q.start = Math.floor(new Date(`${s}T00:00:00`).getTime() / 1000)
    q.end = Math.floor(new Date(`${e}T23:59:59`).getTime() / 1000)
  }
  return q
}

const handleSearch = () => {
  cluepage.value = 1
  fetchCluelist()
}

const resetSearch = () => {
  filterForm.keyword = ''
  filterForm.type = ''
  filterForm.verified = ''
  filterForm.lead_role = ''
  filterForm.status = ''
  dateRange.value = []
  cluepage.value = 1
  fetchCluelist()
}

const fetchCluelist = async () => {
  if (loading.value) return
  loading.value = true
  try {
    const res = await clueApi.list(cluepage.value, cluelimit.value, buildFilterQuery())
    cluelist.value = res.list || []
    cluetotal.value = res.total || 0
    refreshStats()
  } catch (error) {
    console.error('获取线索列表失败:', error)
    cluelist.value = []
    cluetotal.value = 0
  } finally {
    loading.value = false
  }
}

// 统计卡是全局口径（标签写的是「线索总数/已验证/未验证/今日新增」），
// 不能拿当前这一页（10 条）去数 —— 那样「未验证」永远最多 10。
const refreshStats = async () => {
  const todayStart = new Date()
  todayStart.setHours(0, 0, 0, 0)
  const [st, today] = await Promise.all([
    clueApi.statistics().catch(() => []),
    clueApi.list(1, 1, { start: Math.floor(todayStart.getTime() / 1000) }).catch(() => null)
  ])
  const rows = Array.isArray(st) ? st : (st?.list || [])
  const total = rows.reduce((s, x) => s + (x.total || 0), 0)
  const verified = rows.reduce((s, x) => s + (x.verify_total || 0), 0)
  stats.value = {
    total,
    verified,
    unverified: total - verified,
    today: today?.total || 0
  }
}

const deleteClue = async (clue) => {
  try {
    await ElMessageBox.confirm(
      `确定要删除线索 ${clue.name} 吗？`,
      '警告',
      { confirmButtonText: '确定', cancelButtonText: '取消', type: 'warning' }
    )
  } catch {
    return
  }
  try {
    await clueApi.delete(clue.id)
    ElMessage.success(i18n.global.t('线索已删除'))
    fetchCluelist()
  } catch  {
    ElMessage.error(i18n.global.t('删除失败'))
  }
}

const viewClue = (row) => {
  current.value = row
  detailVisible.value = true
}
// UWA-23：分配/编辑此前只弹 toast（「已触发分配」），没有任何指派或编辑界面。
// 现在接入真实 PUT /api/clues/:id：编辑改文本字段，分配改跟进人账号。
const editVisible = ref(false)
const editSaving = ref(false)
const editForm = ref({ id: '', name: '', city: '', address: '', desc: '' })
const assignVisible = ref(false)
const assignSaving = ref(false)
const assignForm = ref({ id: '', name: '', owner_account: '' })

const editClue = (row) => {
  editForm.value = {
    id: row.id,
    name: row.name || '',
    city: row.city || '',
    address: row.address || '',
    desc: row.desc || ''
  }
  editVisible.value = true
}

const submitEdit = async () => {
  const form = editForm.value
  if (!String(form.name || '').trim()) {
    ElMessage.warning(i18n.global.t('请填写线索名称'))
    return
  }
  if (editSaving.value) return
  editSaving.value = true
  try {
    await clueApi.update(form.id, {
      name: form.name,
      city: form.city,
      address: form.address,
      desc: form.desc
    })
    ElMessage.success(i18n.global.t('clue.updated'))
    editVisible.value = false
    fetchCluelist()
  } catch (e) {
    if (!isUserReportedError(e)) ElMessage.error(i18n.global.t('更新失败') + '：' + (e?.message || ''))
  } finally {
    editSaving.value = false
  }
}

const assignClue = (row) => {
  assignForm.value = { id: row.id, name: row.name || '', owner_account: row.owner_account || '' }
  assignVisible.value = true
}

const submitAssign = async () => {
  const form = assignForm.value
  if (!String(form.owner_account || '').trim()) {
    ElMessage.warning(i18n.global.t('请填写跟进人账号'))
    return
  }
  if (assignSaving.value) return
  assignSaving.value = true
  try {
    await clueApi.update(form.id, { owner_account: form.owner_account })
    ElMessage.success(i18n.global.t('clue.assigned') + '：' + form.owner_account)
    assignVisible.value = false
    fetchCluelist()
  } catch (e) {
    if (!isUserReportedError(e)) ElMessage.error(i18n.global.t('分配失败') + '：' + (e?.message || ''))
  } finally {
    assignSaving.value = false
  }
}

const detailVisible = ref(false);
const current = ref(null)

const importDialogVisible = ref(false);
const importForm = ref({ type: '', content: '' })
const importFormRef = ref()

const openImportDialog = () => {
  importForm.value = { type: '', content: '' }
  importDialogVisible.value = true
}

const submitImport = async () => {
  if (!importForm.value.type) {
    ElMessage.error(i18n.global.t('请选择线索类型'))
    return
  }
  if (!importForm.value.content) {
    ElMessage.error(i18n.global.t('请输入线索内容'))
    return
  }
  const lines = importForm.value.content.split('\n')
  const clues = []
  for (const line of lines) {
    if (!line.trim()) continue
    const parts = line.split(',')
    if (parts.length < 2) {
      ElMessage.warning(`跳过无效格式行: ${line}`)
      continue
    }
    clues.push({
      name: parts[0].trim(),
      account: parts[1].trim(),
      city: parts.length > 2 ? parts[2].trim() : '',
      address: parts.length > 3 ? parts[3].trim() : '',
      type: importForm.value.type
    })
  }
  if (clues.length === 0) {
    ElMessage.warning(i18n.global.t('没有有效的线索数据'))
    return
  }
  try {
    const res = await clueApi.import(clues)
    // 后端返回 snake_case（success_count / skip_count），这里两种写法都兼容
    const successCount = res?.success_count ?? res?.successCount ?? 0
    const skipCount = res?.skip_count ?? res?.skipCount ?? 0
    ElMessage.success(`成功导入 ${successCount} 条线索，跳过 ${skipCount} 条重复数据`)
    importDialogVisible.value = false
    importForm.value = { type: '', content: '' }
    fetchCluelist()
  } catch (error) {
    console.error('线索导入失败:', error)
    ElMessage.error(i18n.global.t('线索导入失败'))
  }
}

const handleTextareaInput = (value) => {
  importForm.value.content = value
}
const handleTypeChange = (value) => {
  importForm.value.type = String(value)
}

const formatTime = (val) => {
  if (!val) return '-'
  try {
    // create_time / updated_at 是 unix 秒；直接 new Date(秒) 会落回 1970
    const d = new Date(typeof val === 'number' && val < 1e12 ? val * 1000 : val)
    if (Number.isNaN(d.getTime())) return val
    const pad = (n) => String(n).padStart(2, '0')
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
  } catch  {
    return val
  }
};

// 从通知短链进入（/clue/list?clue_id=xxx）时，列表加载完自动打开该线索详情。
// 短链指向的是「列表 + 定位」，不另造详情页：线索详情本来就是列表里的弹窗，
// 再造一个独立路由会让两处渲染逻辑各写一份、很快漂移。
const route = useRoute()

async function openClueFromQuery() {
  const wanted = String(route.query.clue_id || '').trim()
  if (!wanted) return
  // 当前页没有这条（可能不在第一页）时，按 ID 精确取回，避免"点了链接却找不到"。
  const local = cluelist.value.find((row) => String(row.id) === wanted)
  if (local) {
    viewClue(local)
    return
  }
  // 不在当前页时按 keyword 精确捞一次（列表接口支持关键词），
  // 不新增「单条详情」接口：线索详情就是列表弹窗，多一条接口就多一份口径。
  try {
    const res = await clueApi.list(1, 50, { keyword: wanted })
    const rows = Array.isArray(res) ? res : (res?.list || res?.data?.list || res?.data || [])
    const hit = (Array.isArray(rows) ? rows : []).find((row) => String(row.id) === wanted)
    if (hit) {
      viewClue(hit)
    } else {
      ElMessage.warning(i18n.global.t('未找到该线索，可能已被删除'))
    }
  } catch (e) {
    if (!isUserReportedError(e)) ElMessage.warning(i18n.global.t('未找到该线索，可能已被删除'))
  }
}

onMounted(() => {
  catalog.ensure()
  fetchCluelist().then(openClueFromQuery)
})
</script>

<style lang="scss" scoped>
.clue-list-page {
  padding: 20px;
  display: flex;
  flex-direction: column;
  gap: 16px;

  .header-card {
    .page-header {
      display: flex;
      justify-content: space-between;
      align-items: center;
      gap: 16px;
      .header-text {
        flex: 1;
        h2 {
          margin: 0;
          font-size: 22px;
          color: #303133;
        }
        .subtitle {
          margin: 6px 0 0;
          font-size: 13px;
          color: #909399;
        }
      }
      .header-actions {
        display: flex;
        gap: 8px;
      }
    }
  }

  .stats-row {
    .stat-card {
      .stat-label {
        font-size: 13px;
        color: #909399;
      }
      .stat-value {
        font-size: 24px;
        font-weight: 600;
        margin-top: 8px;
        color: #303133;
      }
    }
  }

  .filter-card {
    .filter-form {
      margin: 0;
    }
  }

  .cell-sub { color: #909399; font-size: 12px; line-height: 1.5; }
  .cell-tag { margin-left: 6px; }

  .table-card {
    .pagination-container {
      margin-top: 16px;
      display: flex;
      justify-content: center;
    }
  }
}
</style>
