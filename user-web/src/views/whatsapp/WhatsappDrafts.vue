<template>
  <div class="page">
    <el-card>
      <template #header>
        <div class="card-header">
          <span>WhatsApp 草稿箱</span>
          <el-button
            v-if="userStore.isAdmin"
            type="primary"
            :icon="Plus"
            @click="openCreate"
          >
            {{ $t('新建草稿') }}
          </el-button>
        </div>
      </template>

      <el-form
        :inline="true"
        :model="search"
        class="search-form"
        @submit.prevent="searchDrafts"
      >
        <el-form-item label="标题">
          <el-input
            v-model="search.title"
            placeholder="搜索标题"
            clearable
            @clear="searchDrafts"
          />
        </el-form-item>
        <el-form-item>
          <el-button
            type="primary"
            :icon="Search"
            native-type="submit"
          >
            搜索
          </el-button>
        </el-form-item>
      </el-form>

      <el-table
        v-loading="loading"
        :data="drafts"
        style="width:100%"
        border
      >
        <el-table-column
          prop="id"
          label="ID"
          width="80"
        />
        <el-table-column
          prop="title"
          label="标题"
          min-width="200"
        >
          <template #default="{ row }">
            <span v-if="row.title">{{ row.title }}</span>
            <span
              v-else
              style="color: var(--el-text-color-placeholder)"
            >未填标题</span>
          </template>
        </el-table-column>
        <el-table-column
          prop="content"
          label="内容"
          min-width="300"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            <span v-if="row.content">{{ row.content }}</span>
            <span
              v-else
              style="color: var(--el-text-color-placeholder)"
            >（空内容）</span>
          </template>
        </el-table-column>
        <el-table-column
          prop="updated_at"
          label="更新时间"
          width="180"
        >
          <template #default="scope">
            {{ formatDate(scope.row.updated_at) }}
          </template>
        </el-table-column>
        <el-table-column
          v-if="userStore.isAdmin"
          label="操作"
          width="200"
          fixed="right"
        >
          <template #default="scope">
            <el-button
              size="small"
              type="primary"
              link
              @click="openEdit(scope.row)"
            >
              编辑
            </el-button>
            <el-button
              size="small"
              type="danger"
              link
              @click="confirmDelete(scope.row)"
            >
              删除
            </el-button>
          </template>
        </el-table-column>
      </el-table>

      <div class="pagination">
        <el-pagination
          :current-page="pagination.page"
          :page-size="pagination.page_size"
          :page-sizes="[10, 20, 50]"
          :total="pagination.total"
          layout="total, sizes, prev, pager, next, jumper"
          @update:page-size="changePageSize"
          @update:current-page="changePage"
        />
      </div>
    </el-card>

    <el-dialog
      v-if="userStore.isAdmin"
      v-model="dialogVisible"
      :title="isEdit ? '编辑草稿' : '新建草稿'"
      width="600px"
      destroy-on-close
    >
      <el-form
        ref="formRef"
        :model="form"
        :rules="rules"
        :disabled="saving"
        label-width="80px"
      >
        <el-form-item
          label="标题"
          prop="title"
        >
          <el-input
            v-model="form.title"
            placeholder="请输入草稿标题"
          />
        </el-form-item>
        <el-form-item
          label="内容"
          prop="content"
        >
          <el-input
            v-model="form.content"
            type="textarea"
            :rows="6"
            placeholder="请输入草稿内容"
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
          @click="submit"
        >
          保存
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import i18n from '@/i18n'

import { ref, reactive, watch, onBeforeUnmount } from 'vue'
import api from '@/api/whatsapp'
import { useUserStore } from '@/stores/user'
import { isUserReportedError } from '@/utils/errorReporting'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Plus, Search } from '@element-plus/icons-vue'

const userStore = useUserStore()
let identityVersion = 0
let listVersion = 0
let editorVersion = 0
let appliedTitle = ''
const loading = ref(false)
const saving = ref(false)
const drafts = ref([])
const dialogVisible = ref(false)
const isEdit = ref(false)
const formRef = ref()

const form = reactive({
  id: null,
  title: '',
  content: ''
})

const rules = {
  title: [{ required: true, whitespace: true, message: i18n.global.t('请输入标题'), trigger: 'blur' }],
  content: [{ required: true, whitespace: true, message: i18n.global.t('请输入内容'), trigger: 'blur' }]
}

const search = reactive({ title: '' })
const pagination = reactive({ page: 1, page_size: 10, total: 0 })

const formatDate = (d) => {
  if (!d) return '-'
  const date = new Date(d)
  return isNaN(date.getTime()) ? '-' : date.toLocaleString('zh-CN', { hour12: false })
}

const load = async () => {
  const version = ++listVersion
  loading.value = true
  try {
    const res = await api.listDrafts({
      page: pagination.page,
      page_size: pagination.page_size,
      title: appliedTitle
    })
    if (version !== listVersion) return
    if (!Array.isArray(res?.list) || !Number.isSafeInteger(res.total) || res.total < 0) {
      throw Error(i18n.global.t('http.unexpectedResponse'))
    }
    const lastPage = Math.max(1, Math.ceil(res.total / pagination.page_size))
    if (pagination.page > lastPage) {
      pagination.page = lastPage
      return load()
    }
    drafts.value = res.list
    pagination.total = res.total
  } catch (error) {
    if (version !== listVersion) return
    if (!isUserReportedError(error)) ElMessage.error(i18n.global.t('加载草稿失败'))
    drafts.value = []
    pagination.total = 0
    pagination.page = 1
  } finally {
    if (version === listVersion) loading.value = false
  }
}

function searchDrafts() {
  appliedTitle = search.title.trim()
  pagination.page = 1
  load()
}

function changePageSize(size) {
  pagination.page_size = size
  pagination.page = 1
  load()
}

function changePage(page) {
  if (pagination.page === page || page < 1) return
  pagination.page = page
  load()
}

const openCreate = () => {
  if (!userStore.isAdmin || saving.value) return
  editorVersion++
  isEdit.value = false
  Object.assign(form, { id: null, title: '', content: '' })
  dialogVisible.value = true
}

const openEdit = (row) => {
  if (!userStore.isAdmin || saving.value || !row.id) return
  editorVersion++
  isEdit.value = true
  Object.assign(form, { id: row.id, title: row.title, content: row.content })
  dialogVisible.value = true
}

watch(dialogVisible, visible => {
  if (visible) return
  editorVersion++
  saving.value = false
  formRef.value?.clearValidate()
  Object.assign(form, { id: null, title: '', content: '' })
}, { flush: 'sync' })

const submit = async () => {
  if (!userStore.isAdmin || !dialogVisible.value || saving.value || !formRef.value) return
  const version = editorVersion
  const editing = isEdit.value
  const id = form.id
  if (editing && !id) return
  saving.value = true
  try {
    const valid = await formRef.value.validate().catch(() => false)
    if (!valid || version !== editorVersion || id !== form.id || !userStore.isAdmin) return
    const payload = { title: form.title.trim(), content: form.content }
    if (editing) await api.updateDraft(id, payload)
    else await api.createDraft(payload)
    if (version !== editorVersion) return
    ElMessage.success(i18n.global.t(editing ? '更新成功' : '创建成功'))
    dialogVisible.value = false
    load()
  } catch (err) {
    if (version === editorVersion && !isUserReportedError(err)) ElMessage.error(err?.message || i18n.global.t('http.requestFailed'))
  } finally {
    if (version === editorVersion) saving.value = false
  }
}

const confirmDelete = async (row) => {
  if (!userStore.isAdmin || !row.id) return
  const id = row.id
  const version = identityVersion
  try {
    await ElMessageBox.confirm(`确认删除草稿 "${row.title}"?`, '提示', { type: 'warning' })
    if (version !== identityVersion || !userStore.isAdmin) return
    await api.deleteDraft(id)
    if (version !== identityVersion) return
    ElMessage.success(i18n.global.t('删除成功'))
    load()
  } catch (err) {
    if (version === identityVersion && err !== 'cancel' && err !== 'close' && !isUserReportedError(err)) {
      ElMessage.error('删除失败: ' + (err?.message || '未知错误'))
    }
  }
}

function invalidateRequests() {
  identityVersion++
  editorVersion++
  listVersion++
}

watch([() => userStore.userInfo.tenant_id, () => userStore.userInfo.id, () => userStore.isAdmin], () => {
  invalidateRequests()
  dialogVisible.value = false
  drafts.value = []
  pagination.total = 0
  search.title = ''
  searchDrafts()
}, { immediate: true, flush: 'sync' })
onBeforeUnmount(invalidateRequests)
</script>

<style scoped>
.page { padding: 20px; }
.card-header { display: flex; justify-content: space-between; align-items: center; font-weight: 600; }
.search-form { margin-bottom: 16px; }
.pagination { margin-top: 20px; display: flex; justify-content: flex-end; }
</style>
