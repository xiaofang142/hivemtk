<template>
  <div class="geo-site-config">
    <el-card shadow="never">
      <template #header>
        <div class="card-header">
          <span>🏠 静态站部署配置</span>
          <el-button
            type="primary"
            @click="openDialog()"
          >
            + 新增站点
          </el-button>
        </div>
      </template>

      <el-table
        v-loading="loading"
        :data="list"
        border
        stripe
        size="small"
      >
        <el-table-column
          prop="domain"
          label="域名"
        />
        <el-table-column
          prop="provider"
          label="提供商"
          width="120"
        >
          <template #default="{ row }">
            <el-tag size="small">
              {{ row.provider || 'cloudflare' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          prop="hugo_path"
          label="Hugo 路径"
          show-overflow-tooltip
        />
        <el-table-column
          prop="git_repo"
          label="Git 仓库"
          show-overflow-tooltip
        />
        <el-table-column
          label="健康"
          width="80"
        >
          <template #default="{ row }">
            <el-tag
              :type="row.health_score > 80 ? 'success' : row.health_score > 40 ? 'warning' : 'danger'"
              size="small"
            >
              {{ row.health_score || 0 }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="状态"
          width="80"
        >
          <template #default="{ row }">
            <el-tag
              :type="row.active ? 'success' : 'info'"
              size="small"
            >
              {{ row.active ? '启用' : '停用' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="操作"
          width="180"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              size="small"
              @click="openDialog(row)"
            >
              编辑
            </el-button>
            <el-button
              size="small"
              type="danger"
              :loading="deletingId === row.id"
              :disabled="deletingId === row.id"
              @click="remove(row)"
            >
              删除
            </el-button>
          </template>
        </el-table-column>
      </el-table>

      <div class="pager">
        <el-pagination
          v-model:current-page="page"
          v-model:page-size="limit"
          :total="total"
          :page-sizes="[20, 50, 100]"
          layout="total, sizes, prev, pager, next"
          @size-change="load"
          @current-change="load"
        />
      </div>
    </el-card>

    <!-- Dialog -->
    <el-dialog
      v-model="dialogVisible"
      :title="isEdit ? '编辑站点' : '新增站点'"
      width="560px"
    >
      <el-form
        :model="form"
        label-width="100px"
      >
        <el-form-item
          label="域名"
          required
        >
          <el-input
            v-model="form.domain"
            placeholder="example.com"
          />
        </el-form-item>
        <el-form-item label="提供商">
          <el-select
            v-model="form.provider"
            style="width:100%"
          >
            <el-option
              label="Cloudflare Pages"
              value="cloudflare"
            />
            <el-option
              label="GitHub Pages"
              value="github"
            />
            <el-option
              label="Vercel"
              value="vercel"
            />
            <el-option
              label="自托管"
              value="self"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="Hugo 路径">
          <el-input
            v-model="form.hugo_path"
            placeholder="/tmp/hivemtk-geo-sites/<tenant_id>/my-site"
          />
          <div class="field-hint">
            必须位于服务端 GEO_SITE_ROOT 的当前租户子目录下。
          </div>
        </el-form-item>
        <el-form-item label="Git 仓库">
          <el-input
            v-model="form.git_repo"
            placeholder="https://github.com/xxx/xxx.git"
          />
          <div class="field-hint">
            仅支持公网 HTTPS 仓库地址，不支持 SSH（git@）或内网地址。
          </div>
        </el-form-item>
        <el-form-item label="构建说明">
          <el-alert
            type="info"
            :closable="false"
            title="部署命令已停用：服务器不再执行自定义命令（安全）。Git 推送后由托管平台（GitHub Actions / Cloudflare Pages）自动构建。"
          />
        </el-form-item>
        <el-form-item label="启用">
          <el-switch v-model="form.active" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">
          取消
        </el-button>
        <el-button
          type="primary"
          :loading="saving"
          :disabled="saving"
          @click="save"
        >
          保存
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { ref, onMounted } from 'vue'
import { geoApi } from '@/api/geo'
import { ElMessage, ElMessageBox } from 'element-plus'
import { isUserReportedError } from '@/utils/errorReporting'

const list = ref([])
const page = ref(1)
const limit = ref(20)
const total = ref(0)

const dialogVisible = ref(false)
const isEdit = ref(false)
const loading = ref(false)
const saving = ref(false)
const deletingId = ref('')
const form = ref({
  id: '', domain: '', provider: 'cloudflare',
  hugo_path: '', git_repo: '', active: true,
})

function resetForm() {
  form.value = {
    id: '', domain: '', provider: 'cloudflare',
    hugo_path: '', git_repo: '', active: true,
  }
  isEdit.value = false
}

function requestErrorMessage(error, fallback) {
  return error?.response?.data?.message || error?.message || fallback
}

function normalizeDomain(value) {
  return String(value || '').trim().toLowerCase().replace(/\.$/, '')
}

function isValidDomain(value) {
  const domain = normalizeDomain(value)
  if (!domain || domain.length > 253 || /[\s\\/?#@:]/.test(domain)) return false
  const labels = domain.split('.')
  if (labels.length < 2) return false
  const tld = labels[labels.length - 1]
  if (!/^[a-z]{2,63}$/.test(tld)) return false
  return labels.every((label) => /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(label))
}

function isValidGitRepo(value) {
  const repo = String(value || '').trim()
  if (!repo) return true
  if (!repo.startsWith('https://') || /[\s\\]/.test(repo)) return false
  try {
    const url = new URL(repo)
    return url.protocol === 'https:' && Boolean(url.hostname) && !url.username && !url.password &&
      !url.search && !url.hash
  } catch {
    return false
  }
}

async function load() {
  loading.value = true
  try {
    const res = await geoApi.listSites({ page: page.value, limit: limit.value })
    list.value = res?.list || []
    total.value = res?.total || 0
  } catch (e) {
    if (!isUserReportedError(e)) ElMessage.error(requestErrorMessage(e, '站点列表加载失败'))
  } finally {
    loading.value = false
  }
}

function openDialog(row) {
  if (row) {
    form.value = {
      id: row.id,
      domain: row.domain || '',
      provider: row.provider || 'cloudflare',
      hugo_path: row.hugo_path || '',
      git_repo: row.git_repo || '',
      active: row.active !== false,
    }
    isEdit.value = true
  } else {
    resetForm()
  }
  dialogVisible.value = true
}

async function save() {
  if (saving.value) return
  const domain = normalizeDomain(form.value.domain)
  if (!isValidDomain(domain)) {
    ElMessage.warning('请输入有效域名，如 example.com（不含协议、端口或路径）')
    return
  }
  const gitRepo = String(form.value.git_repo || '').trim()
  if (!isValidGitRepo(gitRepo)) {
    ElMessage.warning('Git 仓库仅支持公网 HTTPS 地址，如 https://github.com/xxx/xxx.git')
    return
  }
  const payload = {
    domain,
    provider: form.value.provider || 'cloudflare',
    hugo_path: String(form.value.hugo_path || '').trim(),
    git_repo: gitRepo,
    active: form.value.active !== false,
  }
  saving.value = true
  try {
    if (isEdit.value) {
      await geoApi.updateSite(form.value.id, payload)
    } else {
      await geoApi.createSite(payload)
    }
    ElMessage.success('已保存')
    dialogVisible.value = false
    await load()
  } catch (e) {
    if (!isUserReportedError(e)) ElMessage.error(requestErrorMessage(e, '保存失败'))
  } finally {
    saving.value = false
  }
}

async function remove(row) {
  if (deletingId.value) return
  try {
    await ElMessageBox.confirm(`确认删除 ${row.domain} ?`, '警告', { type: 'warning' })
  } catch {
    return
  }
  deletingId.value = row.id
  try {
    await geoApi.deleteSite(row.id)
    ElMessage.success('已删除')
    await load()
  } catch (e) {
    if (!isUserReportedError(e)) ElMessage.error(requestErrorMessage(e, '删除失败'))
  } finally {
    deletingId.value = ''
  }
}

onMounted(load)
</script>

<style scoped>
.card-header { display: flex; justify-content: space-between; align-items: center; }
.field-hint { margin-top: 4px; color: #909399; font-size: 12px; line-height: 1.5; }
.pager { display: flex; justify-content: flex-end; margin-top: 12px; }
</style>
