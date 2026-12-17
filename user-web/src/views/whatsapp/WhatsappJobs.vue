<template>
  <div class="page">
    <el-card>
      <template #header>
        <div class="card-header">
          <span>WhatsApp {{ $t('menu.whatsappJobs') }}</span>
        </div>
      </template>

      <el-alert
        :title="jobText('creationUnavailable')"
        type="warning"
        show-icon
        :closable="false"
      />
      <el-form
        :inline="true"
        class="search-form"
      >
        <el-form-item :label="jobText('pageStatus')">
          <el-select
            v-model="pageStatus"
            :placeholder="$t('全部')"
            style="width: 160px"
            clearable
          >
            <el-option
              v-for="(option, status) in jobStatuses"
              :key="status"
              :label="$t(option.label)"
              :value="status"
            />
          </el-select>
        </el-form-item>
        <el-form-item>
          <el-button
            type="primary"
            :loading="loading"
            @click="load"
          >
            {{ $t('刷新') }}
          </el-button>
        </el-form-item>
      </el-form>

      <el-table
        v-loading="loading"
        :data="visibleJobs"
        style="width:100%"
        border
      >
        <el-table-column
          prop="id"
          label="ID"
          min-width="180"
        />
        <el-table-column
          prop="draft_id"
          :label="`${$t('草稿')} ID`"
          min-width="200"
        />
        <el-table-column
          prop="status"
          :label="$t('状态')"
          width="100"
        >
          <template #default="scope">
            <el-tag :type="jobStatuses[scope.row.status]?.type || 'info'">
              {{ getStatusText(scope.row.status) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          prop="total"
          :label="jobText('total')"
          width="80"
          align="center"
        />
        <el-table-column
          prop="success"
          :label="$t('成功')"
          width="80"
          align="center"
        />
        <el-table-column
          prop="failed"
          :label="$t('失败')"
          width="80"
          align="center"
        />
        <el-table-column
          prop="created_at"
          :label="$t('reachPipeline.createdAt')"
          width="180"
        >
          <template #default="scope">
            {{ fmtTime(scope.row.created_at) }}
          </template>
        </el-table-column>
        <el-table-column
          :label="$t('操作')"
          width="150"
          fixed="right"
        >
          <template #default="scope">
            <el-button
              size="small"
              type="primary"
              link
              @click="viewJob(scope.row)"
            >
              {{ $t('详情') }}
            </el-button>
            <el-button
              v-if="userStore.isAdmin"
              size="small"
              type="danger"
              link
              @click="confirmDelete(scope.row)"
            >
              {{ $t('删除') }}
            </el-button>
          </template>
        </el-table-column>
      </el-table>

      <div class="pagination">
        <el-pagination
          v-model:current-page="pagination.page"
          v-model:page-size="pagination.page_size"
          :page-sizes="[10, 20, 50]"
          :total="pagination.total"
          layout="total, sizes, prev, pager, next, jumper"
          @size-change="changePageSize"
          @current-change="load"
        />
      </div>
    </el-card>

    <el-dialog
      v-model="showDetail"
      :title="$t('详情')"
      width="min(720px, 95vw)"
    >
      <el-descriptions
        :column="2"
        border
      >
        <el-descriptions-item label="ID">
          {{ detail.id }}
        </el-descriptions-item>
        <el-descriptions-item :label="`${$t('草稿')} ID`">
          {{ detail.draft_id }}
        </el-descriptions-item>
        <el-descriptions-item :label="$t('状态')">
          <el-tag :type="jobStatuses[detail.status]?.type || 'info'">
            {{ getStatusText(detail.status) }}
          </el-tag>
        </el-descriptions-item>
        <el-descriptions-item :label="jobText('total')">
          {{ detail.total }}
        </el-descriptions-item>
        <el-descriptions-item :label="$t('成功')">
          {{ detail.success }}
        </el-descriptions-item>
        <el-descriptions-item :label="$t('失败')">
          {{ detail.failed }}
        </el-descriptions-item>
        <el-descriptions-item :label="$t('reachPipeline.createdAt')">
          {{ fmtTime(detail.created_at) }}
        </el-descriptions-item>
        <el-descriptions-item :label="$t('更新时间')">
          {{ fmtTime(detail.updated_at) }}
        </el-descriptions-item>
      </el-descriptions>
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage, ElMessageBox } from 'element-plus'
import { deleteJob, getJob, listJobs } from '@/api/whatsapp'
import { useUserStore } from '@/stores/user'
import { isUserReportedError } from '@/utils/errorReporting'
import { toList } from '@/utils/list'
import { fmtTime } from '@/utils/time'

const { t: translate } = useI18n({ useScope: 'global' })
const { t: jobText } = useI18n({
  useScope: 'local',
  messages: {
    zh: {
      creationUnavailable: () => '已暂停新建任务。服务端无法按指定号码发送，会从线索库选取收件人并轮换发送账号。仍可查阅历史任务。',
      pageStatus: () => '本页状态',
      total: () => '总数',
      deleteRecord: () => '删除任务记录不会停止发送。确认删除这条记录？'
    },
    en: {
      creationUnavailable: () => 'New jobs are paused. The server selects recipients from the lead list and rotates sending accounts, ignoring specified numbers. You can still review past jobs.',
      pageStatus: () => 'Status on this page',
      total: () => 'Total',
      deleteRecord: () => 'Deleting the record will not stop delivery. Delete this job record?'
    }
  }
})
const userStore = useUserStore()
const loading = ref(false)
const jobs = ref([])
const showDetail = ref(false)
const detail = ref({})
const pageStatus = ref('')
const pagination = reactive({ page: 1, page_size: 10, total: 0 })
const jobStatuses = {
  pending: { label: '待执行', type: 'info' },
  running: { label: '进行中', type: 'warning' },
  finished: { label: '已完成', type: 'success' },
  failed: { label: '失败', type: 'danger' }
}
const visibleJobs = computed(() => pageStatus.value ? jobs.value.filter(job => job.status === pageStatus.value) : jobs.value)
const getStatusText = status => jobStatuses[status]?.label ? translate(jobStatuses[status].label) : status || '-'
let listRequest = 0
let detailRequest = 0
let identityVersion = 0

async function load() {
  const request = ++listRequest
  loading.value = true
  try {
    const response = await listJobs({ page: pagination.page, page_size: pagination.page_size })
    if (request !== listRequest) return
    jobs.value = toList(response)
    pagination.total = response?.total ?? jobs.value.length
  } catch (error) {
    if (request !== listRequest) return
    jobs.value = []
    pagination.total = 0
    if (!isUserReportedError(error)) ElMessage.error(translate('加载任务失败'))
  } finally {
    if (request === listRequest) loading.value = false
  }
}

function changePageSize() {
  pagination.page = 1
  load()
}

async function viewJob(row) {
  const request = ++detailRequest
  try {
    const job = await getJob(row.id)
    if (request !== detailRequest) return
    if (job?.id !== row.id) return ElMessage.error(translate('加载任务失败'))
    detail.value = job
    showDetail.value = true
  } catch (error) {
    if (request === detailRequest && !isUserReportedError(error)) ElMessage.error(translate('加载任务失败'))
  }
}

async function confirmDelete(row) {
  const identity = identityVersion
  if (!userStore.isAdmin || !row.id) return
  try {
    await ElMessageBox.confirm(`${jobText('deleteRecord')} ${row.id}`, translate('确认删除'), { type: 'warning' })
    if (identity !== identityVersion || !userStore.isAdmin) return
    await deleteJob(row.id)
    if (identity !== identityVersion) return
    ElMessage.success(translate('删除成功'))
    if (jobs.value.length === 1 && pagination.page > 1) pagination.page--
    load()
  } catch (error) {
    if (identity === identityVersion && !isUserReportedError(error)) ElMessage.error(translate('删除失败'))
  }
}

watch([() => userStore.userInfo.tenant_id, () => userStore.userInfo.id], () => {
  identityVersion++
  detailRequest++
  showDetail.value = false
  detail.value = {}
  jobs.value = []
  pagination.page = 1
  pagination.total = 0
  pageStatus.value = ''
  load()
}, { immediate: true })

onBeforeUnmount(() => {
  identityVersion++
  listRequest++
  detailRequest++
})
</script>

<style scoped>
.page { padding: 20px; }
.card-header { display: flex; justify-content: space-between; align-items: center; font-weight: 600; }
.search-form { margin-top: 16px; }
.pagination { margin-top: 20px; display: flex; justify-content: flex-end; }
</style>
