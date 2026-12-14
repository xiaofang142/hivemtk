<template>
  <div class="short-link-stats-container">
    <div class="page-header">
      <h2>{{ $t('短链统计') }}</h2>
      <div class="action-buttons">
        <el-button
          type="primary"
          @click="statsDialog.openAll()"
        >
          <el-icon><DataAnalysis /></el-icon>
          {{ $t('总体统计') }}
        </el-button>
      </div>
    </div>


    <div class="search-form">
      <el-form
        :inline="true"
        :model="searchForm"
        class="search-form-content"
      >
        <el-form-item :label="$t('短码')">
          <el-input
            v-model="searchForm.short_code"
            :placeholder="$t('请输入短码')"
            clearable
          />
        </el-form-item>
        <el-form-item :label="$t('原始URL')">
          <el-input
            v-model="searchForm.original_url"
            :placeholder="$t('请输入原始URL')"
            clearable
          />
        </el-form-item>
        <el-form-item>
          <el-button
            type="primary"
            @click="handleSearch"
          >
            <el-icon><Search /></el-icon>
            {{ $t('搜索') }}
          </el-button>
          <el-button @click="resetSearch">
            <el-icon><RefreshRight /></el-icon>
            {{ $t('重置') }}
          </el-button>
        </el-form-item>
      </el-form>
    </div>


    <el-table
      v-loading="loading"
      :data="shortLinkList"
      border
      style="width: 100%"
    >
      <el-table-column
        prop="id"
        label="ID"
        width="80"
      />
      <el-table-column
        prop="short_code"
        :label="$t('短码')"
        width="120"
      />
      <el-table-column
        prop="original_url"
        :label="$t('原始URL')"
        min-width="200"
        show-overflow-tooltip
      />
      <el-table-column
        prop="title"
        :label="$t('标题')"
        min-width="150"
        show-overflow-tooltip
      />
      <el-table-column
        prop="click_count"
        :label="$t('累计点击次数')"
        width="120"
      />
      <el-table-column
        prop="status_str"
        :label="$t('状态')"
        width="100"
      >
        <template #default="scope">
          <el-tag :type="getStatusType(scope.row)">
            {{ scope.row.status_str }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column
        label="操作"
        width="200"
        fixed="right"
      >
        <template #default="scope">
          <el-button
            type="primary"
            size="small"
            @click="statsDialog.open(scope.row.id)"
          >
            <el-icon><DataAnalysis /></el-icon>
            统计
          </el-button>
          <el-button
            type="success"
            size="small"
            @click="handleShare(scope.row)"
          >
            <el-icon><Share /></el-icon>
            分享
          </el-button>
        </template>
      </el-table-column>
    </el-table>


    <div class="pagination-container">
      <el-pagination
        :current-page="pagination.page"
        :page-size="pagination.pageSize"
        :page-sizes="[10, 20, 50, 100]"
        layout="total, sizes, prev, pager, next, jumper"
        :total="pagination.total"
        @size-change="handleSizeChange"
        @current-change="handleCurrentChange"
      />
    </div>

    <ShortLinkStatsDialog ref="statsDialog" />

    <el-dialog
      v-model="shareDialogVisible"
      title="分享短链"
      width="500px"
    >
      <div
        v-loading="shareLoading"
        class="share-content"
      >
        <el-form label-width="80px">
          <el-form-item label="短链地址">
            <el-input
              v-model="shareData.short_url"
              readonly
            >
              <template #append>
                <el-button @click="copyToClipboard(shareData.short_url)">
                  复制
                </el-button>
              </template>
            </el-input>
          </el-form-item>
          <el-form-item label="二维码">
            <div class="qr-code-container">
              <img
                v-if="shareData.qr_code"
                :src="shareData.qr_code"
                alt="二维码"
              >
              <div
                v-else
                class="qr-code-placeholder"
              >
                二维码生成中...
              </div>
            </div>
          </el-form-item>
        </el-form>
      </div>
    </el-dialog>
  </div>
</template>

<script setup>
import i18n from '@/i18n'

import { ref, reactive, onMounted } from 'vue'
import { ElMessage } from 'element-plus'
import { DataAnalysis, Share, Search, RefreshRight } from '@element-plus/icons-vue'
import { shortLinkApi } from '@/api/shortLink'
import ShortLinkStatsDialog from './ShortLinkStatsDialog.vue'
import { copyToClipboard as writeClipboard } from '@/utils/clipboard.js'

const loading = ref(false);
const shareLoading = ref(false)
const shortLinkList = ref([])
const shareDialogVisible = ref(false)
const shareData = ref({})

const statsDialog = ref(null)

const searchForm = reactive({
  short_code: '',
  original_url: ''
});

const pagination = reactive({
  page: 1,
  pageSize: 10,
  total: 0
});

onMounted(() => fetchShortLinkList())

const fetchShortLinkList = async () => {
  loading.value = true
  try {
    const params = {
      page: pagination.page,
      page_size: pagination.pageSize,
      short_code: searchForm.short_code,
      original_url: searchForm.original_url
    }
    const res = await shortLinkApi.getList(params)
    shortLinkList.value = res.list || [];
    pagination.total = res.total || 0
  } catch (error) {
    ElMessage.error(i18n.global.t('获取短链列表失败'))
    console.error(error)
  } finally {
    loading.value = false
  }
};

const getStatusType = (row) => {
  if (row.status === 2)
    return 'danger';
  if (row.expire_time && new Date(row.expire_time) < new Date())
    return 'warning';
  return 'success';
}

const handleSearch = () => {
  pagination.page = 1
  fetchShortLinkList()
}

const resetSearch = () => {
  searchForm.short_code = ''
  searchForm.original_url = ''
  pagination.page = 1
  fetchShortLinkList()
}

const handleSizeChange = (val) => {
  pagination.pageSize = val
  pagination.page = 1
  fetchShortLinkList()
}

const handleCurrentChange = (val) => {
  pagination.page = val
  fetchShortLinkList()
}

const handleShare = async (row) => {
  shareDialogVisible.value = true
  shareLoading.value = true

  try {
    const res = await shortLinkApi.share(row.id)
    shareData.value = res;
  } catch (error) {
    ElMessage.error(i18n.global.t('获取分享信息失败'))
    console.error(error)
  } finally {
    shareLoading.value = false
  }
}

const copyToClipboard = async (text) => {
  const copied = await writeClipboard(text)
  if (copied) {
    ElMessage.success(i18n.global.t('复制成功'))
  } else {
    ElMessage.error(i18n.global.t('复制失败'))
  }
}
</script>

<style lang="scss" scoped>
.short-link-stats-container {
  padding: 20px;

  .page-header {
    display: flex;
    justify-content: space-between;
    align-items: center;
    margin-bottom: 20px;

    h2 {
      margin: 0;
      font-size: 24px;
      color: #303133;
    }

    .action-buttons {
      display: flex;
      gap: 10px;
    }
  }

  .search-form {
    margin-bottom: 20px;
    padding: 15px;
    background-color: #f5f7fa;
    border-radius: 4px;

    .search-form-content {
      margin: 0;
    }
  }

  .pagination-container {
    margin-top: 20px;
    display: flex;
    justify-content: center;
  }

  .share-content {
    .qr-code-container {
      display: flex;
      justify-content: center;
      align-items: center;
      padding: 10px;

      img {
        width: 200px;
        height: 200px;
      }

      .qr-code-placeholder {
        width: 200px;
        height: 200px;
        display: flex;
        justify-content: center;
        align-items: center;
        background-color: #f5f7fa;
        color: #909399;
      }
    }
  }
}
</style>
