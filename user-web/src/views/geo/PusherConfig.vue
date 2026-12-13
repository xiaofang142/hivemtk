<template>
  <div class="geo-pusher-config">
    <el-card shadow="never">
      <template #header>
        <div class="card-header">
          <span>🔑 {{ $t('menu.geoPusherConfig') }}</span>
          <el-button
            type="primary"
            @click="openDialog()"
          >
            + 新增平台
          </el-button>
        </div>
      </template>

      <el-alert
        type="info"
        :closable="false"
        style="margin-bottom:12px"
      >
        <template #title>
          {{ t('configRequirements') }}
        </template>
      </el-alert>

      <el-table
        :data="list"
        border
        stripe
        size="small"
      >
        <el-table-column
          prop="platform"
          label="引擎"
          width="120"
        >
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="platformTag(row.platform)"
            >
              {{ row.platform }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="日配额"
          width="160"
        >
          <template #default="{ row }">
            {{ row.used_today }}/{{ row.daily_limit < 0 ? '∞' : row.daily_limit }}
          </template>
        </el-table-column>
        <el-table-column
          label="状态"
          width="100"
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
          prop="updated_at"
          label="更新时间"
          width="180"
        >
          <template #default="{ row }">
            {{ fmtTime(row.updated_at) }}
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

    <el-dialog
      v-model="dialogVisible"
      :title="isEdit ? '编辑平台' : '新增平台'"
      width="560px"
      :show-close="!saving"
      :close-on-click-modal="!saving"
      :close-on-press-escape="!saving"
      @closed="form.config_json_text = ''"
    >
      <el-form
        :model="form"
        :disabled="saving"
        label-width="100px"
      >
        <el-form-item
          label="平台"
          required
        >
          <el-select
            v-model="form.platform"
            :disabled="isEdit"
            style="width:100%"
          >
            <el-option
              label="百度 (主动推送)"
              value="baidu"
            />
            <el-option
              label="Google (Indexing API)"
              value="google"
            />
            <el-option
              label="IndexNow (Bing/Yandex/Naver)"
              value="indexnow"
            />
          </el-select>
        </el-form-item>
        <el-form-item
          label="配置 JSON"
          :required="!isEdit"
        >
          <div v-if="editingPusher?.has_key">
            {{ t('storedConfig') }} {{ editingPusher.key_names?.join(', ') }}
          </div>
          <div v-if="isEdit">
            {{ t('replacementHint') }}
          </div>
          <el-input
            v-model="form.config_json_text"
            type="textarea"
            :rows="5"
            :placeholder="configExamples[form.platform]"
          />
        </el-form-item>
        <el-form-item label="日配额">
          <el-input-number
            v-model="form.daily_limit"
            :min="Math.min(-1, editingPusher?.daily_limit ?? -1)"
            :max="Math.max(100000, editingPusher?.daily_limit ?? 0)"
          />
          <span style="margin-left:8px">{{ t('quotaHint') }}</span>
        </el-form-item>
        <el-form-item label="启用">
          <el-switch v-model="form.active" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button
          :disabled="saving"
          @click="dialogVisible = false"
        >
          取消
        </el-button>
        <el-button
          type="primary"
          :loading="saving"
          @click="save"
        >
          保存
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, ref, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { geoApi } from '@/api/geo'
import { isUserReportedError } from '@/utils/errorReporting'
import { ElMessage, ElMessageBox } from 'element-plus'
import { fmtTime } from '@/utils/time'

const { t } = useI18n({
  useScope: 'local',
  messages: {
    zh: {
      configRequirements: () => '百度需要 site 和 token。Google 的 projects 数组中每项需要 client_email 和 private_key。IndexNow 需要 host 和 key。',
      storedConfig: () => '已保存配置',
      replacementHint: () => '留空保留原配置。填写完整 JSON 将替换整份配置。',
      invalidConfig: () => '请填写完整的 JSON 对象，并检查平台必填字段。',
      quotaHint: () => '0 表示不可推送，-1 表示无限额。',
      invalidLimit: () => '日配额须为 -1 或非负整数。'
    },
    en: {
      configRequirements: () => 'Baidu requires site and token. Each entry in the Google projects array needs client_email and private_key. IndexNow requires host and key.',
      storedConfig: () => 'Saved configuration',
      replacementHint: () => 'Leave blank to keep the current configuration. Enter a complete JSON object to replace it.',
      invalidConfig: () => 'Enter a complete JSON object with all required platform fields.',
      quotaHint: () => '0 blocks pushes. Use -1 for unlimited pushes.',
      invalidLimit: () => 'Enter -1 or a non-negative integer for the daily quota.'
    }
  }
})
const configExamples = {
  baidu: '{"site":"","token":""}',
  google: '{"projects":[{"client_email":"","private_key":""}]}',
  indexnow: '{"host":"","key":""}'
}
const list = ref([])
const page = ref(1)
const limit = ref(20)
const total = ref(0)
const dialogVisible = ref(false)
const saving = ref(false)
const editingPusher = ref(null)
const isEdit = computed(() => !!editingPusher.value)
const form = ref({})

function platformTag(p) {
  const m = { baidu: 'warning', google: 'primary', indexnow: 'success', toutiao: 'info', shenma: 'info' }
  return m[p] || ''
}

async function load() {
  try {
    const res = await geoApi.listPushers({ page: page.value, limit: limit.value })
    list.value = res?.list || []
    total.value = res?.total || 0
  } catch (error) {
    if (!isUserReportedError(error)) ElMessage.error(t('加载失败'))
  }
}

function openDialog(row = null) {
  editingPusher.value = row
  form.value = {
    platform: row?.platform ?? '',
    daily_limit: row ? row.daily_limit : 0,
    active: row ? row.active : true,
    config_json_text: ''
  }
  dialogVisible.value = true
}

function parseConfig(platform, text) {
  let config
  try {
    config = JSON.parse(text)
  } catch {
    return null
  }
  if (!config || typeof config !== 'object' || Array.isArray(config) || !Object.keys(config).length) return null
  const present = value => typeof value === 'string' && value.trim() !== ''
  if (platform === 'baidu' && !(present(config.site) && present(config.token))) return null
  if (platform === 'indexnow' && !(present(config.host) && present(config.key))) return null
  if (platform === 'google') {
    if (!Array.isArray(config.projects) || !config.projects.length) return null
    if (!config.projects.every(project => present(project?.client_email) && present(project?.private_key))) return null
  }
  return config
}

async function save() {
  if (saving.value) return
  const original = editingPusher.value
  const { platform, daily_limit, active, config_json_text } = form.value
  if (!original && !platform) return ElMessage.warning(t('请选择平台'))
  const payload = original ? {} : { platform }
  if (!original || daily_limit !== original.daily_limit) {
    if (!Number.isSafeInteger(daily_limit) || daily_limit < -1) return ElMessage.warning(t('invalidLimit'))
    payload.daily_limit = daily_limit
  }
  if (!original || active !== original.active) payload.active = active
  if (!original || config_json_text.trim()) {
    const config = parseConfig(platform, config_json_text)
    if (!config) return ElMessage.warning(t('invalidConfig'))
    payload.config_json = config
  }
  if (!Object.keys(payload).length) {
    dialogVisible.value = false
    return
  }
  saving.value = true
  try {
    if (original) {
      await geoApi.updatePusher(original.id, payload)
    } else {
      await geoApi.createPusher(payload)
    }
    ElMessage.success('已保存')
    dialogVisible.value = false
    load()
  } catch (e) {
    if (!isUserReportedError(e)) ElMessage.error(e?.response?.data?.message || '保存失败')
  } finally {
    saving.value = false
  }
}

async function remove(row) {
  try {
    await ElMessageBox.confirm(`确认删除 ${row.platform} ?`, '警告', { type: 'warning' })
    await geoApi.deletePusher(row.id)
    ElMessage.success('已删除')
    load()
  } catch (error) {
    if (!isUserReportedError(error)) ElMessage.error(t('删除失败'))
  }
}

onMounted(load)
</script>

<style scoped>
.card-header { display: flex; justify-content: space-between; align-items: center; }
.pager { display: flex; justify-content: flex-end; margin-top: 12px; }
</style>
