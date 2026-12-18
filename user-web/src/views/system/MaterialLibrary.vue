<template>
  <div class="material-library">
    <el-card>
      <template #header>
        <div class="card-header">
          <span>{{ $t('素材库管理') }}</span>
          <div class="header-actions">
            <el-button
              type="primary"
              @click="handleUpload"
            >
              {{ $t('上传素材') }}
            </el-button>
            <el-button
              type="success"
              @click="handleCreateCategory"
            >
              分类管理
            </el-button>
          </div>
        </div>
      </template>

      
      <div class="search-bar">
        <el-form
          :inline="true"
          :model="searchForm"
        >
          <el-form-item label="分类">
            <el-select
              v-model="searchForm.categoryId"
              placeholder="全部分类"
              clearable
              style="width: 160px"
            >
              <el-option
                label="全部分类"
                value=""
              />
              <el-option
                v-for="category in categories"
                :key="category.id"
                :label="category.name"
                :value="category.id"
              />
            </el-select>
          </el-form-item>
          <el-form-item label="类型">
            <el-select
              v-model="searchForm.type"
              placeholder="全部类型"
              clearable
              style="width: 140px"
            >
              <el-option
                label="全部类型"
                value=""
              />
              <el-option
                v-for="(label, type) in materialTypes"
                :key="type"
                :label="label"
                :value="type"
              />
            </el-select>
          </el-form-item>
          <el-form-item label="关键词">
            <el-input
              v-model="searchForm.keyword"
              placeholder="请输入素材名称"
              clearable
              @keyup.enter="handleSearch"
            />
          </el-form-item>
          <el-form-item>
            <el-button
              type="primary"
              @click="handleSearch"
            >
              搜索
            </el-button>
            <el-button @click="handleReset">
              重置
            </el-button>
          </el-form-item>
        </el-form>
      </div>

      
      <div
        v-loading="loading"
        class="material-grid"
      >
        <div
          v-for="material in materialList"
          :key="material.id"
          class="material-item"
        >
          <div class="material-preview">
            <img
              v-if="material.type === 'image'"
              :src="material.url"
              :alt="material.name"
              @error="handleImageError"
            >
            <div
              v-else
              class="material-icon"
            >
              <el-icon :size="48">
                <VideoPlay v-if="material.type === 'video'" />
                <Headset v-else-if="material.type === 'audio'" />
                <Document v-else />
              </el-icon>
            </div>
            <div class="material-actions">
              <el-button
                type="primary"
                link
                @click.stop="handleCopyUrl(material.url)"
              >
                复制链接
              </el-button>
              <el-button
                type="danger"
                link
                @click.stop="handleDelete(material)"
              >
                删除
              </el-button>
            </div>
          </div>
          <div class="material-info">
            <div class="material-name">
              {{ material.name }}
            </div>
            <div class="material-meta">
              <span>{{ formatFileSize(material.size) }}</span>
              <span>{{ getTypeLabel(material.type) }}</span>
              <span>使用{{ material.usage_count ?? '—' }}次</span>
            </div>
          </div>
        </div>
      </div>

      
      <el-alert
        v-if="listFailed"
        :title="$t('获取素材列表失败')"
        type="error"
        :closable="false"
      >
        <el-button @click="loadMaterialList">
          重试
        </el-button>
      </el-alert>
      <el-empty
        v-else-if="!loading && materialList.length === 0"
        :description="hasActiveFilter ? '没有符合条件的素材，试试调整分类或关键词' : '素材库还是空的，点右上角「上传素材」开始积累'"
        class="material-empty"
      />

      
      <div class="pagination">
        <el-pagination
          v-model:current-page="pagination.current"
          v-model:page-size="pagination.pageSize"
          :total="pagination.total"
          :page-sizes="[12, 24, 48, 96]"
          layout="total, sizes, prev, pager, next, jumper"
          @size-change="handleSizeChange"
          @current-change="handleCurrentChange"
        />
      </div>
    </el-card>

    
    <el-dialog
      v-model="uploadDialogVisible"
      title="上传素材"
      width="600px"
      :show-close="!uploading"
      :close-on-click-modal="!uploading"
      :close-on-press-escape="!uploading"
      @close="handleUploadClose"
    >
      <el-form
        ref="uploadFormRef"
        :model="uploadForm"
        label-width="100px"
      >
        <el-form-item
          label="选择分类"
          prop="categoryId"
        >
          <el-select
            v-model="uploadForm.categoryId"
            :disabled="uploading"
            placeholder="请选择分类"
          >
            <el-option
              v-for="category in categories"
              :key="category.id"
              :label="category.name"
              :value="category.id"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="上传文件">
          <el-upload
            ref="uploadRef"
            v-model:file-list="fileList"
            drag
            action="#"
            :auto-upload="false"
            :multiple="true"
            :disabled="uploading"
            :accept="materialExtensions.join(',')"
          >
            <el-icon class="el-icon--upload">
              <upload-filled />
            </el-icon>
            <div class="el-upload__text">
              拖拽文件到此处或 <em>点击上传</em>
            </div>
            <template #tip>
              <div class="el-upload__tip">
                支持图片、视频、音频、文档格式，单个文件不超过{{ maxSizeMB }}MB
              </div>
            </template>
          </el-upload>
        </el-form-item>
      </el-form>

      <template #footer>
        <el-button
          :disabled="uploading"
          @click="uploadDialogVisible = false"
        >
          取消
        </el-button>
        <el-button
          type="primary"
          :loading="uploading"
          @click="handleUploadSubmit"
        >
          开始上传
        </el-button>
      </template>
    </el-dialog>

    
    <el-dialog
      v-model="categoryDialogVisible"
      title="分类管理"
      width="500px"
      :show-close="!savingCategory"
      :close-on-click-modal="!savingCategory"
      :close-on-press-escape="!savingCategory"
      @close="handleCancelCategory"
    >
      <div class="category-list">
        <div
          v-for="category in categories"
          :key="category.id"
          class="category-item"
        >
          <span>{{ category.name }} · {{ getTypeLabel(category.type) }}</span>
          <div class="category-actions">
            <el-button
              type="primary"
              link
              :disabled="savingCategory"
              @click="handleEditCategory(category)"
            >
              编辑
            </el-button>
            <el-button
              type="danger"
              link
              :disabled="savingCategory"
              @click="handleDeleteCategory(category)"
            >
              删除
            </el-button>
          </div>
        </div>
      </div>

      <div
        v-if="showCategoryForm"
        class="category-form"
      >
        <el-input
          v-model="categoryForm.name"
          :disabled="savingCategory"
          :maxlength="100"
          placeholder="请输入分类名称"
        />
        <el-select
          v-if="!categoryForm.id"
          v-model="categoryForm.type"
          :disabled="savingCategory"
          placeholder="选择类型"
        >
          <el-option
            v-for="(label, type) in materialTypes"
            :key="type"
            :value="type"
            :label="label"
          />
        </el-select>
        <el-button
          type="primary"
          :loading="savingCategory"
          @click="handleSaveCategory"
        >
          保存
        </el-button>
        <el-button
          :disabled="savingCategory"
          @click="handleCancelCategory"
        >
          取消
        </el-button>
      </div>

      <div
        v-else
        class="category-add"
      >
        <el-button
          type="primary"
          link
          @click="handleAddCategory"
        >
          + {{ $t('materialLibrary.createCategory') }}
        </el-button>
      </div>
    </el-dialog>
  </div>
</template>

<script setup>
import { rtNum } from '@/utils/runtimeConfig'
import i18n from '@/i18n'

import { ref, reactive, computed, onMounted } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Document, VideoPlay, Headset, UploadFilled } from '@element-plus/icons-vue'
import {
  getMaterialList,
  uploadMaterial,
  deleteMaterial,
  getMaterialCategories,
  createMaterialCategory,
  updateMaterialCategory,
  deleteMaterialCategory
} from '@/api/material'
import { copyToClipboard } from '@/utils/clipboard.js'

const loading = ref(false)
const listFailed = ref(false)
let listRequest = 0
let categoryRequest = 0
const savingCategory = ref(false)
const materialList = ref([])
const categories = ref([])
const uploadDialogVisible = ref(false)
const categoryDialogVisible = ref(false)
const showCategoryForm = ref(false)
const uploadRef = ref(null)
const uploadFormRef = ref(null)

const materialTypes = { image: '图片', video: '视频', audio: '音频', file: '文档' }
const materialExtensions = [
  '.jpg', '.jpeg', '.png', '.gif', '.webp', '.bmp', '.mp4', '.mov', '.webm', '.avi', '.mkv',
  '.mp3', '.wav', '.m4a', '.aac', '.ogg', '.flac', '.pdf', '.doc', '.docx', '.xls', '.xlsx',
  '.ppt', '.pptx', '.txt', '.md', '.csv'
]
const maxSizeMB = computed(() => rtNum('frontend_ui', 'material_max_size_mb', 10))

const searchForm = reactive({
  categoryId: '',
  type: '',
  keyword: ''
});

const hasActiveFilter = computed(() =>
  Boolean(searchForm.categoryId || searchForm.type || String(searchForm.keyword || '').trim()));

const uploadForm = reactive({
  categoryId: ''
})

const categoryForm = reactive({
  id: null,
  type: '',
  name: ''
})

const fileList = ref([])
const uploading = ref(false)

const validateMaterialFile = (file) => {
  if (!file || !file.raw) return '文件内容为空'
  if (file.raw.size > maxSizeMB.value * 1024 * 1024) return i18n.global.t('文件大小不能超过{size}MB', { size: maxSizeMB.value })
  if (!materialExtensions.some(extension => file.raw.name.toLowerCase().endsWith(extension))) return `不支持的素材格式：${file.raw.name}`
  return ''
}

const pagination = reactive({
  current: 1,
  pageSize: 12,
  total: 0
})

const getTypeLabel = type => materialTypes[type] || (type === 'document' ? '文档' : '其他')

const formatFileSize = (size) => {
  if (size < 1024) return size + ' B'
  if (size < 1024 * 1024) return (size / 1024).toFixed(1) + ' KB'
  if (size < 1024 * 1024 * 1024) return (size / (1024 * 1024)).toFixed(1) + ' MB'
  return (size / (1024 * 1024 * 1024)).toFixed(1) + ' GB'
}

const loadMaterialList = async () => {
  const request = ++listRequest
  listFailed.value = false
  loading.value = true
  try {
    const params = {
      page: pagination.current,
      limit: pagination.pageSize,
      ...searchForm
    }
    const response = await getMaterialList(params)
    if (request !== listRequest) return
    if (!Array.isArray(response?.list) || !Number.isInteger(response.total)) throw new Error('获取素材列表失败')
    materialList.value = response.list
    pagination.total = response.total
  } catch {
    if (request !== listRequest) return
    materialList.value = []
    pagination.total = 0
    listFailed.value = true
  } finally {
    if (request === listRequest) loading.value = false
  }
}

const loadCategories = async () => {
  const request = ++categoryRequest
  try {
    const allCategories = new Map()
    for (let page = 1; ; page++) {
      const response = await getMaterialCategories({ page, limit: 100 })
      if (request !== categoryRequest) return
      if (!Array.isArray(response?.list) || !Number.isInteger(response.total)) throw new Error('获取分类列表失败')
      const previousCount = allCategories.size
      for (const category of response.list) allCategories.set(category.id, category)
      if (allCategories.size >= response.total) break
      if (allCategories.size === previousCount) throw new Error('分类分页无效')
    }
    categories.value = [...allCategories.values()]
  } catch (error) {
    if (request === categoryRequest && error.response?.status !== 401) {
      ElMessage.error(i18n.global.t('获取分类列表失败'))
    }
  }
}

const handleSearch = () => {
  pagination.current = 1
  loadMaterialList()
}

const handleReset = () => {
  searchForm.categoryId = ''
  searchForm.type = ''
  searchForm.keyword = ''
  handleSearch()
}

const handleSizeChange = (size) => {
  pagination.pageSize = size
  loadMaterialList()
}

const handleCurrentChange = (page) => {
  pagination.current = page
  loadMaterialList()
}

const handleUpload = () => {
  uploadDialogVisible.value = true
}

const handleCreateCategory = () => {
  categoryDialogVisible.value = true
}

const handleUploadSubmit = async () => {
  if (uploading.value) return
  if (!uploadForm.categoryId) {
    ElMessage.error(i18n.global.t('请选择分类'))
    return
  }
  if (fileList.value.length === 0) {
    ElMessage.error(i18n.global.t('请选择文件'))
    return
  }
  const invalid = fileList.value.map(validateMaterialFile).find(Boolean)
  if (invalid) {
    ElMessage.error(invalid)
    return
  }
  const files = [...fileList.value]
  const categoryId = uploadForm.categoryId
  uploading.value = true
  const succeeded = []
  let reused = 0
  try {
    for (const file of files) {
      const formData = new FormData()
      formData.append('file', file.raw)
      formData.append('category_id', categoryId)
      const result = await uploadMaterial(formData)
      if (result?.category_id != null && String(result.category_id) !== String(categoryId)) reused++
      succeeded.push(file)
    }
    if (!reused) ElMessage.success(i18n.global.t('上传成功'))
    uploadDialogVisible.value = false
  } catch {
    fileList.value = fileList.value.filter((file) => !succeeded.includes(file))
    ElMessage.error(succeeded.length ? `已处理 ${succeeded.length} 个文件，上传中断，可重试剩余文件` : i18n.global.t('上传失败'))
  } finally {
    if (reused) ElMessage.warning(`${reused} 个文件已存在，仍保留在原分类`)
    if (succeeded.length) await loadMaterialList()
    uploading.value = false
  }
}

const handleUploadClose = () => {
  fileList.value = []
  uploadForm.categoryId = ''
}

const handleCopyUrl = async (url) => {
  const absoluteUrl = new URL(url, window.location.origin).href
  const copied = await copyToClipboard(absoluteUrl)
  if (copied) {
    ElMessage.success(i18n.global.t('链接已复制到剪贴板'))
  } else {
    ElMessage.error(i18n.global.t('复制失败'))
  }
}

const handleDelete = async (material) => {
  try {
    await ElMessageBox.confirm('确定要删除该素材吗？', '提示', {
      type: 'warning'
    })
    
    await deleteMaterial(material.id)
    ElMessage.success(i18n.global.t('删除成功'))
    loadMaterialList()
  } catch (error) {
    if (error !== 'cancel') {
      ElMessage.error(i18n.global.t('删除失败'))
    }
  }
}

const handleImageError = (event) => {
  event.target.src = 'data:image/svg+xml;base64,PHN2ZyB3aWR0aD0iNDgiIGhlaWdodD0iNDgiIHZpZXdCb3g9IjAgMCA0OCA0OCIgZmlsbD0ibm9uZSIgeG1sbnM9Imh0dHA6Ly93d3cudzMub3JnLzIwMDAvc3ZnIj4KPHJlY3Qgd2lkdGg9IjQ4IiBoZWlnaHQ9IjQ4IiBmaWxsPSIjRjBGMkY1Ii8+CjxwYXRoIGQ9Ik0yNCAxNkMxOS41ODE3IDE2IDE2IDE5LjU4MTcgMTYgMjRDMTYgMjguNDE4MyAxOS41ODE3IDMyIDI0IDMyQzI4LjQxODMgMzIgMzIgMjguNDE4MyAzMiAyNEMzMiAxOS41ODE3IDI4LjQxODMgMTYgMjQgMTZaIiBmaWxsPSIjQ0NDQ0NDIi8+CjxwYXRoIGQ9Ik0yNCAxOVYyOU0xOSAyNEgyOU0yNCAxNkMxOS41ODE3IDE2IDE2IDE5LjU4MTcgMTYgMjRDMTYgMjguNDE4MyAxOS41ODE3IDMyIDI0IDMyQzI4LjQxODMgMzIgMzIgMjguNDE4MyAzMiAyNEMzMiAxOS41ODE3IDI4LjQxODMgMTYgMjQgMTZaIiBzdHJva2U9IiM5OTk5OTkiIHN0cm9rZS13aWR0aD0iMiIvPgo8L3N2Zz4K'
}

const handleEditCategory = (category) => {
  categoryForm.id = category.id
  categoryForm.name = category.name
  showCategoryForm.value = true
}

const handleDeleteCategory = async (category) => {
  try {
    await ElMessageBox.confirm('确定要删除该分类吗？', '提示', {
      type: 'warning'
    })
    
    await deleteMaterialCategory(category.id)
    if (searchForm.categoryId === category.id) {
      searchForm.categoryId = ''
      handleSearch()
    }
    if (categoryForm.id === category.id) handleCancelCategory()
    ElMessage.success(i18n.global.t('删除成功'))
    loadCategories()
  } catch (error) {
    if (error !== 'cancel') {
      ElMessage.error(i18n.global.t('删除失败'))
    }
  }
}

const handleAddCategory = () => {
  handleCancelCategory()
  showCategoryForm.value = true
}

const handleSaveCategory = async () => {
  if (savingCategory.value) return
  const name = categoryForm.name.trim()
  const { id, type } = categoryForm
  if (!name) {
    ElMessage.error(i18n.global.t('请输入分类名称'))
    return
  }
  if (Array.from(name).length > 100) return ElMessage.error('分类名称不能超过100个字符')
  if (!id && !Object.hasOwn(materialTypes, type)) return ElMessage.error('请选择分类类型')
  savingCategory.value = true
  try {
    if (id) {
      await updateMaterialCategory(id, { name })
      ElMessage.success(i18n.global.t('更新成功'))
    } else {
      await createMaterialCategory({ name, type })
      ElMessage.success(i18n.global.t('创建成功'))
    }
    
    handleCancelCategory()
    await loadCategories()
  } catch {
    ElMessage.error(id ? '更新失败' : '创建失败')
  } finally {
    savingCategory.value = false
  }
}

const handleCancelCategory = () => {
  showCategoryForm.value = false
  categoryForm.id = null
  categoryForm.name = ''
  categoryForm.type = ''
}

onMounted(() => {
  loadCategories()
  loadMaterialList()
})
</script>

<style scoped>
.material-library {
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

.search-bar {
  margin-bottom: 20px;
  padding: 15px;
  background-color: #f5f7fa;
  border-radius: 4px;
}

.material-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(200px, 1fr));
  gap: 20px;
  margin-bottom: 20px;
}

.material-empty {
  padding: 40px 0;
}

.material-item {
  border: 1px solid #e4e7ed;
  border-radius: 4px;
  overflow: hidden;
  transition: all 0.3s;
}

.material-item:hover {
  border-color: #4F46E5;
  box-shadow: 0 2px 12px rgba(0, 0, 0, 0.1);
}

.material-item:hover .material-actions,
.material-item:focus-within .material-actions {
  opacity: 1;
}

@media (hover: none) {
  .material-item .material-actions {
    opacity: 1;
  }
}

.material-preview {
  position: relative;
  width: 100%;
  height: 150px;
  background-color: #f5f7fa;
  display: flex;
  align-items: center;
  justify-content: center;
  overflow: hidden;
}

.material-preview img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.material-icon {
  color: #909399;
}

.material-actions {
  position: absolute;
  top: 0;
  left: 0;
  right: 0;
  bottom: 0;
  background-color: rgba(0, 0, 0, 0.5);
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 10px;
  opacity: 0;
  transition: opacity 0.3s;
}

.material-info {
  padding: 12px;
}

.material-name {
  font-size: 14px;
  color: #303133;
  margin-bottom: 8px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.material-meta {
  font-size: 12px;
  color: #909399;
  display: flex;
  justify-content: space-between;
}

.pagination {
  display: flex;
  justify-content: center;
  margin-top: 20px;
}

.category-list {
  max-height: 300px;
  overflow-y: auto;
  margin-bottom: 20px;
}

.category-item {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 10px;
  border-bottom: 1px solid #e4e7ed;
}

.category-actions {
  display: flex;
  gap: 10px;
}

.category-form {
  display: flex;
  gap: 8px;
  align-items: center;
  margin-top: 20px;
}

.category-add {
  margin-top: 20px;
  text-align: center;
}
</style>
