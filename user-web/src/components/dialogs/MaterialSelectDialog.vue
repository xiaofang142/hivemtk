<template>
  <el-dialog
    v-model="visible"
    :title="$t('素材库选择')"
    width="800px"
    class="material-library-dialog"
  >
    <div
      v-loading="loading"
      class="material-library-content"
      style="display: flex;"
    >
      <div style="width:200px; height: 400px;overflow-y: auto;">
        <div class="material-list">
          <div
            class="material-item"
            role="button"
            tabindex="0"
            :class="{ active: 0 === searchCategoryId }"
            @click="handleCategoryClick(0)"
            @keydown.enter.prevent="handleCategoryClick(0)"
            @keydown.space.prevent="handleCategoryClick(0)"
          >
            <div class="material-info">
              <div class="material-name">
                {{ $t('全部') }}
              </div>
            </div>
          </div>
        </div>
        <div class="material-list">
          <div
            v-for="category in categories"
            :key="category.id"
            class="material-item"
            role="button"
            tabindex="0"
            :class="{ active: category.id === searchCategoryId }"
            @click="handleCategoryClick(category.id)"
            @keydown.enter.prevent="handleCategoryClick(category.id)"
            @keydown.space.prevent="handleCategoryClick(category.id)"
          >
            <div class="material-info">
              <div class="material-name">
                {{ category.name }}
              </div>
            </div>
          </div>
        </div>
      </div>
      <div style="flex:1;height: 400px;overflow-y: auto;">
        <el-input
          v-model="searchKeyword"
          clearable
          :placeholder="$t('输入文件名搜索')"
          prefix-icon="Search"
        />
        <el-empty
          v-if="!loading && !filteredMaterials.length"
          :description="loadFailed ? $t('获取素材列表失败') : $t('暂无数据')"
        />
        <el-radio-group v-model="selectedMaterialId">
          <div class="material-list">
            <div
              v-for="material in filteredMaterials"
              :key="material.id"
              class="material-item"
            >
              <el-radio :value="material.id">
                <div class="material-info">
                  <div class="material-name">
                    {{ material.name }}
                  </div>
                  <div class="material-details">
                    <span class="file-size">{{ formatFileSize(material.size) }}</span>
                    <span class="upload-time">{{ formatDate(material.created_at) }}</span>
                  </div>
                </div>
              </el-radio>
            </div>
          </div>
        </el-radio-group>
      </div>
    </div>
    <template #footer>
      <div class="dialog-footer">
        <el-button @click="visible = false">
          {{ $t('取消') }}
        </el-button>
        <el-button
          type="primary"
          :disabled="loading || !selectedMaterial"
          @click="handleConfirm"
        >
          {{ $t('确定') }}
        </el-button>
      </div>
    </template>
  </el-dialog>
</template>

<script setup>
import { computed, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { getMaterialSelector } from '@/api/material'
import i18n from '@/i18n'
import { isUserReportedError } from '@/utils/errorReporting'
import { formatDate, formatFileSize } from '@/utils/format'

const visible = defineModel('visible', { type: Boolean })
const emit = defineEmits(['confirm'])
const loading = ref(false)
const loadFailed = ref(false)
const categories = ref([])
const materials = ref([])
const searchKeyword = ref('')
const searchCategoryId = ref(0)
const selectedMaterialId = ref(null)

watch(visible, async (open, _, onCleanup) => {
  if (!open) return
  let stale = false
  onCleanup(() => { stale = true })
  searchKeyword.value = ''
  searchCategoryId.value = 0
  selectedMaterialId.value = null
  categories.value = []
  materials.value = []
  loadFailed.value = false
  loading.value = true
  try {
    const selector = await getMaterialSelector({ type: 'image' })
    if (stale) return
    categories.value = selector.categories || []
    materials.value = selector.materials.filter(material => material.type === 'image')
  } catch (error) {
    if (stale) return
    loadFailed.value = true
    if (!isUserReportedError(error)) ElMessage.error(i18n.global.t('获取素材列表失败'))
  } finally {
    if (!stale) loading.value = false
  }
}, { immediate: true })

const handleCategoryClick = (id) => {
  searchCategoryId.value = id
}

const filteredMaterials = computed(() => {
  const keyword = searchKeyword.value.trim().toLowerCase()
  return materials.value.filter(material =>
    (!searchCategoryId.value || material.category_id === searchCategoryId.value) &&
    (!keyword || material.name?.toLowerCase().includes(keyword))
  )
})

const selectedMaterial = computed(() => filteredMaterials.value.find(material => material.id === selectedMaterialId.value))

const handleConfirm = () => {
  const material = selectedMaterial.value
  if (loading.value || !material) return
  const path = typeof material.url === 'string' ? material.url.trim() : ''
  const url = /^\/[^/\\]/.test(path) ? window.location.origin + path : path
  if (!/^https?:\/\//i.test(url) || !URL.canParse(url)) {
    ElMessage.warning(i18n.global.t('请输入有效的图片URL'))
    return
  }
  emit('confirm', [{ ...material, url }])
  visible.value = false
}
</script>

<style scoped>
.active{
  background-color: aquamarine;
}
.material-library-content {
  max-height: 400px;
  overflow-y: auto;
}

.material-item {
  padding: 10px;
  border-bottom: 1px solid #f0f0f0;
  cursor: pointer;
}

.material-info {
  margin-left: 10px;
}

.material-name {
  font-weight: 500;
  margin-bottom: 5px;
}

.material-details {
  font-size: 12px;
  color: #909399;
}

.file-size {
  margin-right: 15px;
}
</style>
