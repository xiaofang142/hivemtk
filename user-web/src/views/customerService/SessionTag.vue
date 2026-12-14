<template>
  <div class="session-tag-page">
    <el-card class="header-card">
      <div>
        <h2>{{ $t('会话标签') }}</h2>
        <p class="subtitle">
          {{ $t('维护客服会话分类标签，用于会话打标、复盘与统计') }}
        </p>
      </div>
      <el-button
        type="primary"
        :disabled="busy"
        @click="openCreate"
      >
        <el-icon><Plus /></el-icon>
        {{ $t('新增标签') }}
      </el-button>
    </el-card>

    <el-card>
      <template #header>
        <div class="card-header">
          <el-space>
            <el-select
              v-model="filterGroup"
              :placeholder="$t('按分组筛选')"
              clearable
              style="width: 180px"
            >
              <el-option
                v-for="g in groups"
                :key="g"
                :label="g"
                :value="g"
              />
            </el-select>
            <el-input
              v-model="search"
              :placeholder="$t('搜索标签名')"
              clearable
              style="width: 220px"
            />
          </el-space>
        </div>
      </template>

      <el-alert
        v-if="loadFailed"
        type="error"
        :title="$t('加载标签失败')"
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
          prop="name"
          :label="$t('标签')"
          min-width="140"
        >
          <template #default="{ row }">
            <el-tag
              :color="row.color"
              effect="dark"
              style="color: #fff"
            >
              {{ row.name }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          prop="code"
          :label="$t('serviceTools.code')"
          min-width="140"
        />
        <el-table-column
          prop="group"
          :label="$t('serviceTools.group')"
          width="140"
        />
        <el-table-column
          prop="description"
          :label="$t('serviceTools.description')"
          min-width="200"
          show-overflow-tooltip
        />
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
              @click="confirmRemoval(row.id, row.name)"
            >
              {{ $t('删除') }}
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-dialog
      v-model="dialogVisible"
      :title="isEdit ? $t('serviceTools.editTag') : $t('新增标签')"
      :show-close="!saving"
      :close-on-click-modal="!saving"
      :close-on-press-escape="!saving"
      width="480px"
    >
      <el-form
        :model="form"
        :disabled="saving"
        label-width="100px"
      >
        <el-form-item
          :label="$t('serviceTools.tagName')"
          required
        >
          <el-input v-model="form.name" />
        </el-form-item>
        <el-form-item
          :label="$t('serviceTools.code')"
          required
        >
          <el-input
            v-model="form.code"
            :disabled="isEdit || saving"
            :placeholder="$t('serviceTools.codeExample')"
          />
        </el-form-item>
        <el-form-item :label="$t('serviceTools.group')">
          <el-input
            v-model="form.group"
            :placeholder="$t('serviceTools.groupExample')"
          />
        </el-form-item>
        <el-form-item :label="$t('serviceTools.color')">
          <el-color-picker v-model="form.color" />
        </el-form-item>
        <el-form-item :label="$t('serviceTools.description')">
          <el-input
            v-model="form.description"
            type="textarea"
            :rows="2"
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

import { ref, reactive, computed } from 'vue'
import { ElMessage } from 'element-plus'
import { Plus } from '@element-plus/icons-vue'
import {
  getSessionTags,
  createSessionTag,
  updateSessionTag,
  deleteSessionTag
} from '@/api/customerService.js'
import { useServiceDirectory } from './useServiceDirectory'

const search = ref('')
const { t } = i18n.global
const {
  rows: tags, groups, groupFilter: filterGroup,
  loading, loadFailed, busy, saving, dialogVisible, load, save, confirmRemoval
} = useServiceDirectory({
  list: getSessionTags, create: createSessionTag, update: updateSessionTag, remove: deleteSessionTag,
  groupField: 'group',
  fieldLimits: () => ({
    name: [t('serviceTools.tagName'), 50], code: [t('serviceTools.code'), 50], group: [t('serviceTools.group'), 50],
    color: [t('serviceTools.color'), 20], description: [t('serviceTools.description'), 200]
  })
})
const isEdit = ref(false)
const form = reactive({
  id: null,
  name: '',
  code: '',
  group: '',
  color: '#4F46E5',
  description: '',
  sort_order: 0
})

const filtered = computed(() => {
  let list = tags.value
  if (filterGroup.value) list = list.filter((t) => t.group === filterGroup.value)
  if (search.value) {
    const kw = search.value.toLowerCase()
    list = list.filter((t) => t.name?.toLowerCase().includes(kw) || t.code?.toLowerCase().includes(kw))
  }
  return list
})

const openCreate = () => {
  isEdit.value = false
  Object.assign(form, {
    id: null, name: '', code: '', group: '', color: '#4F46E5', description: '', sort_order: 0
  })
  dialogVisible.value = true
}

const openEdit = (row) => {
  isEdit.value = true
  const { id, name, code, group, color, description, sort_order } = row
  Object.assign(form, { id, name, code, group, color, description, sort_order })
  dialogVisible.value = true
}

const submit = () => {
  if (!form.name?.trim() || !form.code?.trim()) {
    ElMessage.warning(i18n.global.t('请填写标签名和标识'))
    return
  }
  return save(form.id, {
    name: form.name.trim(),
    code: isEdit.value ? form.code : form.code.trim(),
    group: form.group?.trim() || '',
    color: form.color || '',
    description: form.description,
    sort_order: form.sort_order
  })
}
</script>

<style scoped lang="scss">
.session-tag-page { padding: 20px; }
.header-card {
  margin-bottom: 20px;
  :deep(.el-card__body) { display: flex; justify-content: space-between; align-items: center; }
  h2 { margin: 0 0 8px 0; }
  .subtitle { color: #909399; margin: 0; }
}
.card-header { display: flex; justify-content: space-between; align-items: center; }
</style>
