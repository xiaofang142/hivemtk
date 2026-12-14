<template>
  <div class="quick-reply-page">
    <el-card class="header-card">
      <div>
        <h2>{{ $t('快捷回复') }}</h2>
        <p class="subtitle">
          {{ $t('维护客服常用话术与按渠道分组的回复模板') }}
        </p>
      </div>
      <el-button
        type="primary"
        :disabled="busy"
        @click="openCreate"
      >
        <el-icon><Plus /></el-icon>
        {{ $t('新增快捷回复') }}
      </el-button>
    </el-card>

    <el-card>
      <template #header>
        <div class="card-header">
          <el-space>
            <el-select
              v-model="filterCategory"
              :placeholder="$t('按分类筛选')"
              clearable
              style="width: 180px"
            >
              <el-option
                v-for="c in categories"
                :key="c"
                :label="c"
                :value="c"
              />
            </el-select>
            <el-input
              v-model="search"
              :placeholder="$t('搜索标题/内容')"
              clearable
              style="width: 220px"
            />
          </el-space>
        </div>
      </template>

      <el-alert
        v-if="loadFailed"
        type="error"
        :title="$t('加载快捷回复失败')"
        :closable="false"
      >
        <el-button @click="load">
          {{ $t('重试') }}
        </el-button>
      </el-alert>
      <el-table
        v-else
        v-loading="loading"
        :data="filtered"
        stripe
      >
        <el-table-column
          prop="title"
          :label="$t('serviceTools.replyTitle')"
          min-width="160"
        />
        <el-table-column
          prop="category"
          :label="$t('分类')"
          width="120"
        >
          <template #default="{ row }">
            <el-tag size="small">
              {{ row.category || $t('serviceTools.uncategorized') }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          prop="content"
          :label="$t('内容')"
          min-width="280"
          show-overflow-tooltip
        />
        <el-table-column
          :label="$t('serviceTools.channel')"
          width="120"
        >
          <template #default="{ row }">
            {{ catalog.channelLabel(row.channel) || $t('serviceTools.allChannels') }}
          </template>
        </el-table-column>
        <el-table-column
          prop="sort_order"
          :label="$t('serviceTools.order')"
          width="80"
          align="center"
        />
        <el-table-column
          :label="$t('操作')"
          width="180"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              :disabled="busy"
              @click="openEdit(row)"
            >
              {{ $t('编辑') }}
            </el-button>
            <el-button
              link
              type="danger"
              :disabled="busy"
              @click="confirmRemoval(row.id, row.title)"
            >
              {{ $t('删除') }}
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-dialog
      v-model="dialogVisible"
      :title="isEdit ? $t('serviceTools.editReply') : $t('新增快捷回复')"
      :show-close="!saving"
      :close-on-click-modal="!saving"
      :close-on-press-escape="!saving"
      width="560px"
    >
      <el-form
        :model="form"
        :disabled="saving"
        label-width="100px"
      >
        <el-form-item
          :label="$t('serviceTools.replyTitle')"
          required
        >
          <el-input v-model="form.title" />
        </el-form-item>
        <el-form-item
          :label="$t('分类')"
          required
        >
          <el-input
            v-model="form.category"
            :placeholder="$t('serviceTools.categoryExample')"
          />
        </el-form-item>
        <el-form-item
          :label="$t('内容')"
          required
        >
          <el-input
            v-model="form.content"
            type="textarea"
            :rows="5"
          />
        </el-form-item>
        <el-form-item :label="$t('serviceTools.channel')">
          <ChannelSelect
            v-model="form.channel"
            :disabled="saving"
            :placeholder="$t('serviceTools.channelHint')"
            style="width: 100%"
          />
        </el-form-item>
        <el-form-item :label="$t('serviceTools.order')">
          <el-input-number v-model="form.sort_order" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button
          :disabled="saving"
          @click="dialogVisible = false"
        >
          {{ $t('取消') }}
        </el-button>
        <el-button
          type="primary"
          :loading="saving"
          @click="submit"
        >
          {{ $t('保存') }}
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import i18n from '@/i18n'

import { ref, reactive, computed, onMounted } from 'vue'
import { ElMessage } from 'element-plus'
import { Plus } from '@element-plus/icons-vue'
import {
  getQuickReplies,
  createQuickReply,
  updateQuickReply,
  deleteQuickReply
} from '@/api/customerService.js'
import ChannelSelect from '@/components/ChannelSelect.vue'
import { useChannelCatalogStore } from '@/stores/channelCatalog'
import { useServiceDirectory } from './useServiceDirectory'

const catalog = useChannelCatalogStore()
const search = ref('')
const { t } = i18n.global
const {
  rows: replies, groups: categories, groupFilter: filterCategory,
  loading, loadFailed, busy, saving, dialogVisible, load, save, confirmRemoval
} = useServiceDirectory({
  list: getQuickReplies, create: createQuickReply, update: updateQuickReply, remove: deleteQuickReply,
  groupField: 'category',
  fieldLimits: () => ({ title: [t('serviceTools.replyTitle'), 100], category: [t('分类'), 50], channel: [t('serviceTools.channel'), 20] })
})
const isEdit = ref(false)
const form = reactive({
  id: null,
  title: '',
  category: '',
  content: '',
  channel: '',
  sort_order: 0
})

const filtered = computed(() => {
  let list = replies.value
  if (filterCategory.value) list = list.filter((r) => r.category === filterCategory.value)
  if (search.value) {
    const kw = search.value.toLowerCase()
    list = list.filter(
      (r) => r.title?.toLowerCase().includes(kw) || r.content?.toLowerCase().includes(kw)
    )
  }
  return list
})

const openCreate = () => {
  isEdit.value = false
  Object.assign(form, { id: null, title: '', category: '', content: '', channel: '', sort_order: 0 })
  dialogVisible.value = true
}

const openEdit = (row) => {
  isEdit.value = true
  const { id, title, category, content, channel, sort_order } = row
  Object.assign(form, { id, title, category, content, channel, sort_order })
  dialogVisible.value = true
}

const submit = () => {
  if (!form.title?.trim() || !form.content?.trim()) {
    ElMessage.warning(i18n.global.t('请填写标题和内容'))
    return
  }
  if (!form.category?.trim()) {
    ElMessage.warning(i18n.global.t('请输入分类名称'))
    return
  }
  return save(form.id, {
    title: form.title.trim(),
    category: form.category.trim(),
    content: form.content,
    channel: form.channel || '',
    sort_order: form.sort_order
  })
}

onMounted(() => catalog.ensure())
</script>

<style scoped lang="scss">
.quick-reply-page { padding: 20px; }
.header-card {
  margin-bottom: 20px;
  :deep(.el-card__body) { display: flex; justify-content: space-between; align-items: center; }
  h2 { margin: 0 0 8px 0; }
  .subtitle { color: #909399; margin: 0; }
}
.card-header { display: flex; justify-content: space-between; align-items: center; }
</style>
