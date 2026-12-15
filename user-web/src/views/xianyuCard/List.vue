<template>
  <div class="xianyu-card-container">
    <el-card class="box-card">
      <template #header>
        <div class="card-header">
          <span>{{ $t('闲鱼卡片管理') }}</span>
          <div class="header-actions">
            <el-button
              type="primary"
              icon="DataAnalysis"
              @click="goToStats"
            >
              {{ $t('统计分析') }}
            </el-button>
            <el-button
              type="primary"
              icon="Plus"
              @click="handleAdd"
            >
              {{ $t('添加卡片') }}
            </el-button>
          </div>
        </div>
      </template>

      
      <el-form
        :inline="true"
        :model="searchForm"
        class="search-form"
        @submit.prevent
      >
        <el-form-item label="关键词">
          <el-input
            v-model="searchForm.keyword"
            placeholder="标题、描述或标签"
            clearable
            @keydown.enter.prevent="handleSearch"
            @clear="handleSearch"
          />
        </el-form-item>
        <el-form-item label="状态">
          <el-select
            v-model="searchForm.is_active"
            placeholder="请选择"
            clearable
            @clear="handleSearch"
          >
            <el-option
              label="激活"
              :value="true"
            />
            <el-option
              label="禁用"
              :value="false"
            />
          </el-select>
        </el-form-item>
        <el-form-item>
          <el-button
            type="primary"
            @click="handleSearch"
          >
            搜索
          </el-button>
          <el-button @click="resetSearch">
            重置
          </el-button>
        </el-form-item>
      </el-form>

      
      <el-table
        v-loading="loading"
        :data="tableData"
        style="width: 100%"
      >
        <el-table-column
          prop="id"
          label="ID"
          width="80"
        />
        <el-table-column
          prop="title"
          label="标题"
          width="180"
        />
        <el-table-column
          prop="description"
          label="描述"
          show-overflow-tooltip
        />
        <el-table-column
          label="图片"
          width="120"
        >
          <template #default="scope">
            <el-image
              v-if="scope.row.image_url"
              style="width: 100px; height: 100px"
              :src="scope.row.image_url"
              :preview-src-list="[scope.row.image_url]"
              fit="cover"
            >
              <template #error>
                <div class="img-error-fallback">
                  {{ $t('图片加载失败') }}
                </div>
              </template>
            </el-image>
          </template>
        </el-table-column>
        <el-table-column
          prop="view_count"
          label="浏览数"
          width="100"
        />
        <el-table-column
          prop="click_count"
          label="点击数"
          width="100"
        />
        <el-table-column
          prop="share_count"
          label="分享数"
          width="100"
        />
        <el-table-column
          label="状态"
          width="80"
        >
          <template #default="scope">
            <el-tag :type="scope.row.is_active ? 'success' : 'danger'">
              {{ scope.row.is_active ? '激活' : '禁用' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="操作"
          width="280"
          fixed="right"
        >
          <template #default="scope">
            <el-button
              size="small"
              @click="handleEdit(scope.row)"
            >
              编辑
            </el-button>
            <el-button
              size="small"
              type="danger"
              @click="handleDelete(scope.row)"
            >
              删除
            </el-button>
            <el-button
              size="small"
              type="primary"
              @click="handleStats(scope.row)"
            >
              统计
            </el-button>
            <el-button
              size="small"
              type="info"
              @click="handleCopyLink(scope.row)"
            >
              复制链接
            </el-button>
          </template>
        </el-table-column>
      </el-table>

      
      <div class="pagination-container">
        <el-pagination
          v-model:current-page="currentPage"
          v-model:page-size="pageSize"
          :page-sizes="[10, 20, 50, 100]"
          :total="total"
          layout="total, sizes, prev, pager, next, jumper"
          @size-change="handleSizeChange"
          @current-change="handleCurrentChange"
        />
      </div>
    </el-card>

    
    <el-dialog
      v-model="dialogVisible"
      :title="dialogTitle"
      width="600px"
      :close-on-click-modal="false"
      :close-on-press-escape="!submitting"
      :show-close="!submitting"
    >
      <el-form
        ref="formRef"
        :model="form"
        :rules="rules"
        :disabled="submitting"
        label-width="100px"
        @submit.prevent
      >
        <el-form-item
          label="标题"
          prop="title"
        >
          <el-input
            v-model="form.title"
            placeholder="请输入标题"
          />
        </el-form-item>
        <el-form-item
          label="描述"
          prop="description"
        >
          <el-input
            v-model="form.description"
            type="textarea"
            :rows="3"
            placeholder="请输入描述"
          />
        </el-form-item>
        <el-form-item
          label="图片"
          prop="image_url"
        >
          <el-input
            v-model="form.image_url"
            placeholder="请输入图片URL"
          >
            <template #append>
              <el-button @click="selectImage">
                选择
              </el-button>
            </template>
          </el-input>
        </el-form-item>
        <el-form-item
          label="跳转链接"
          prop="redirect_url"
        >
          <el-input
            v-model="form.redirect_url"
            placeholder="请输入跳转链接"
          />
        </el-form-item>
        <el-form-item
          label="域名池"
          prop="domain_pool_id"
        >
          <el-select 
            v-model="form.domain_pool_id" 
            placeholder="请选择域名池" 
            clearable
            style="width: 100%"
          >
            <el-option
              v-for="item in domainPoolOptions"
              :key="item.id"
              :label="item.name"
              :value="item.id"
            >
              <span style="float: left">{{ item.name }}</span>
              <span style="float: right; color: #8492a6; font-size: 13px">{{ item.domain }}</span>
            </el-option>
          </el-select>
        </el-form-item>
        <el-form-item
          label="标签"
          prop="tags"
        >
          <el-input
            v-model="form.tags"
            placeholder="请输入标签，多个标签用逗号分隔"
          />
        </el-form-item>
        <el-form-item
          label="状态"
          prop="is_active"
        >
          <el-switch
            v-model="form.is_active"
            active-text="激活"
            inactive-text="禁用"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <span class="dialog-footer">
          <el-button
            :disabled="submitting"
            @click="dialogVisible = false"
          >取消</el-button>
          <el-button
            type="primary"
            :loading="submitting"
            @click="submitForm"
          >确定</el-button>
        </span>
      </template>
    </el-dialog>

    
    <MaterialSelectDialog
      v-model:visible="imageDialogVisible"
      @confirm="handleImageSelected"
    />
  </div>
</template>

<script setup>
import i18n from '@/i18n'

import { ref, reactive, onMounted } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { useRouter } from 'vue-router'
import MaterialSelectDialog from '@/components/dialogs/MaterialSelectDialog.vue'
import { domainPoolApi } from '@/api/domainPool'
import { copyToClipboard } from '@/utils/clipboard.js'
import { isUserReportedError } from '@/utils/errorReporting'
import {
  getXianyuCardList,
  getXianyuCard,
  createXianyuCard,
  updateXianyuCard,
  deleteXianyuCard,
  generateXianyuShortLink
} from '@/api/xianyuCard'

const router = useRouter()

const tableData = ref([]);
const loading = ref(false)
let latestListRequest = 0
const total = ref(0)
const currentPage = ref(1)
const pageSize = ref(10)

const domainPoolOptions = ref([]);

const searchForm = reactive({
  keyword: '',
  is_active: null
});

const dialogVisible = ref(false);
const dialogTitle = ref('')
const formRef = ref()
const submitting = ref(false)
let latestEditRequest = 0
const newCardForm = () => ({
  id: null,
  title: '',
  description: '',
  image_url: '',
  redirect_url: 'https://www.xianyu.com',
  tags: '',
  is_active: true,
  domain_pool_id: null
})
const form = ref(newCardForm())

const imageDialogVisible = ref(false);

const rules = {
  title: [
    { required: true, message: i18n.global.t('请输入卡片标题'), trigger: 'blur' },
    { max: 255, message: i18n.global.t('标题长度不能超过255个字符'), trigger: 'blur' }
  ],
  description: [
    { required: true, message: i18n.global.t('请输入卡片描述'), trigger: 'blur' },
    { max: 500, message: i18n.global.t('描述长度不能超过500个字符'), trigger: 'blur' }
  ],
  image_url: [
    { required: true, message: i18n.global.t('请输入图片URL'), trigger: 'blur' },
    { type: 'url', message: i18n.global.t('请输入有效的URL'), trigger: 'blur' }
  ],
  redirect_url: [
    { required: true, message: i18n.global.t('请输入跳转链接'), trigger: 'blur' },
    { type: 'url', message: i18n.global.t('请输入有效的URL'), trigger: 'blur' }
  ],
  tags: [
    { max: 255, message: i18n.global.t('标签长度不能超过255个字符'), trigger: 'blur' }
  ]
};

const getDomainPoolList = async () => {
  try {
    const res = await domainPoolApi.getList({ page: 1, page_size: 100 })
    domainPoolOptions.value = res.list || [];
  } catch (error) {
    ElMessage.error(i18n.global.t('获取域名池列表失败'))
    console.error(error)
  }
};

const fetchData = async () => {
  const requestId = ++latestListRequest
  loading.value = true
  try {
    const params = {
      page: currentPage.value,
      page_size: pageSize.value,
      keyword: searchForm.keyword,
      is_active: searchForm.is_active ?? null
    }
    const res = await getXianyuCardList(params)
    if (requestId !== latestListRequest) return
    tableData.value = res.list || [];
    total.value = res.total || 0
  } catch (error) {
    if (requestId === latestListRequest && !isUserReportedError(error)) ElMessage.error(i18n.global.t('获取列表失败'))
  } finally {
    if (requestId === latestListRequest) loading.value = false
  }
};

const handleSearch = () => {
  currentPage.value = 1
  fetchData()
};

const resetSearch = () => {
  searchForm.keyword = ''
  searchForm.is_active = null
  handleSearch()
};

const handleSizeChange = (val) => {
  pageSize.value = val
  handleSearch()
};

const handleCurrentChange = (val) => {
  currentPage.value = val
  fetchData()
}

const handleAdd = () => {
  latestEditRequest += 1
  dialogTitle.value = '添加闲鱼卡片'
  form.value = newCardForm()
  formRef.value?.clearValidate()
  dialogVisible.value = true
};

const handleEdit = async (row) => {
  const requestId = ++latestEditRequest
  try {
    const res = await getXianyuCard(row.id)
    if (requestId !== latestEditRequest) return
    dialogTitle.value = '编辑闲鱼卡片'
    form.value = { ...res }
    formRef.value?.clearValidate()
    dialogVisible.value = true
  } catch (error) {
    if (requestId === latestEditRequest && !isUserReportedError(error)) ElMessage.error(i18n.global.t('获取详情失败'))
  }
};

const submitForm = async () => {
  if (submitting.value || imageDialogVisible.value || !dialogVisible.value) return
  submitting.value = true
  const editing = Boolean(form.value.id)
  try {
    const valid = await formRef.value.validate().catch(() => false)
    if (!valid) return
    if (editing) {
      await updateXianyuCard(form.value)
    } else {
      await createXianyuCard(form.value)
    }
    ElMessage.success(i18n.global.t(editing ? '更新成功' : '创建成功'))
    dialogVisible.value = false
    fetchData()
  } catch (error) {
    if (!isUserReportedError(error)) ElMessage.error(i18n.global.t(editing ? '更新失败' : '创建失败'))
  } finally {
    submitting.value = false
  }
};

const handleDelete = (row) => {
  ElMessageBox.confirm('确定要删除这张卡片吗？', '提示', {
    confirmButtonText: '确定',
    cancelButtonText: '取消',
    type: 'warning'
  }).then(async () => {
    try {
      await deleteXianyuCard(row.id)
      ElMessage.success(i18n.global.t('删除成功'))
      fetchData()
    } catch  {
      ElMessage.error(i18n.global.t('删除失败'))
    }
  }).catch(() => {})
};

const handleCopyLink = async (row) => {
  try {
    let linkUrl = '';
    if (row.short_link_url) {
      linkUrl = window.location.origin + row.short_link_url;
    } else {
      try {
        const res = await generateXianyuShortLink(row.id)
        linkUrl = window.location.origin + res.short_link_url;
        row.short_link_url = res.short_link_url;
        row.short_code = res.short_code
      } catch (apiError) {
        console.error('生成短链接API调用失败:', apiError)
        linkUrl = row.redirect_url || window.location.origin + '/xianyu/card/' + row.id;
      }
    }
    
    const copied = await copyToClipboard(linkUrl)
    if (copied) {
      ElMessage.success(i18n.global.t('链接已复制到剪贴板'))
    } else {
      ElMessage.error(i18n.global.t('复制链接失败，请手动复制链接'))
    }
  } catch (error) {
    ElMessage.error(i18n.global.t('复制链接失败'))
    console.error('复制链接错误:', error)
  }
};

const handleStats = (row) => {
  router.push(`/xianyu-card-stats/${row.id}`)
};

const goToStats = () => {
  router.push('/xianyu/stats')
};

const selectImage = () => {
  imageDialogVisible.value = true
};

const handleImageSelected = ([material]) => {
  if (!material?.url) return
  form.value.image_url = material.url
  formRef.value?.clearValidate('image_url')
};

onMounted(() => {
  fetchData()
  getDomainPoolList()
})
</script>

<style scoped>
.xianyu-card-container {
  padding: 20px;
}

.card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
}

.header-actions {
  display: flex;
  gap: 10px;
}

.search-form {
  margin-bottom: 20px;
}

.pagination-container {
  margin-top: 20px;
  display: flex;
  justify-content: flex-end;
}
</style>
