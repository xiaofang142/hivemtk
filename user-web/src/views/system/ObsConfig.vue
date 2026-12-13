<template>
  <div class="obs-config">
    <el-card>
      <template #header>
        <div class="card-header">
          <span>{{ $t('云存储配置') }}</span>
          <el-button
            type="primary"
            :disabled="busy || loadFailed"
            @click="openDraft()"
          >
            {{ $t('新增配置') }}
          </el-button>
        </div>
      </template>

      <el-alert
        :title="t('storageScope')"
        type="info"
        :closable="false"
        show-icon
      />
      <el-alert
        v-if="loadFailed"
        :title="$t('获取配置列表失败')"
        type="error"
        :closable="false"
      >
        <el-button @click="loadConfigList()">
          {{ $t('重试') }}
        </el-button>
      </el-alert>
      <el-table
        v-else
        v-loading="loading"
        :data="configList"
        border
      >
        <el-table-column
          prop="name"
          :label="t('configName')"
          width="150"
        />
        <el-table-column
          prop="provider"
          :label="t('provider')"
          width="120"
        >
          <template #default="{ row }">
            <el-tag :type="providers[row.provider]?.type || 'info'">
              {{ providers[row.provider]?.label || row.provider }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('location')"
          min-width="240"
        >
          <template #default="{ row }">
            <span v-if="row.provider === 'local'">
              {{ row.endpoint || t('serverDefault') }}
            </span>
            <span v-else>
              {{ row.bucket || '-' }}
            </span>
          </template>
        </el-table-column>
        <el-table-column
          prop="domain"
          :label="t('publicPrefix')"
          min-width="180"
        >
          <template #default="{ row }">
            <span v-if="row.domain">{{ row.domain }}</span>
            <span
              v-else
              class="muted"
            >-</span>
          </template>
        </el-table-column>
        <el-table-column
          prop="is_default"
          :label="t('defaultConfig')"
          width="120"
        >
          <template #default="{ row }">
            <el-tag
              v-if="row.is_default"
              :type="row.status === 'active' ? 'success' : 'warning'"
            >
              {{ row.status === 'active' ? t('defaultConfig') : t('ineffective') }}
            </el-tag>
            <span v-else>-</span>
          </template>
        </el-table-column>
        <el-table-column
          prop="status"
          :label="$t('状态')"
          width="100"
        >
          <template #default="{ row }">
            <el-tag :type="statuses[row.status]?.type || 'info'">
              {{ statuses[row.status]?.label || row.status || '-' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          :label="$t('操作')"
          width="300"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              type="primary"
              link
              :disabled="busy"
              @click="handleTest(row)"
            >
              {{ row.provider === 'local' ? t('testWrite') : t('checkFields') }}
            </el-button>
            <el-button
              type="primary"
              link
              :disabled="busy || !providers[row.provider]"
              @click="openDraft(row)"
            >
              {{ $t('编辑') }}
            </el-button>
            <el-button
              v-if="canSetDefault(row)"
              type="success"
              link
              :disabled="busy"
              @click="handleSetDefault(row)"
            >
              {{ t('setDefault') }}
            </el-button>
            <el-button
              type="danger"
              link
              :disabled="busy || row.is_default !== false"
              @click="handleDelete(row)"
            >
              {{ $t('删除') }}
            </el-button>
          </template>
        </el-table-column>
      </el-table>
      <el-pagination
        v-if="pagination.total > 0 && !loadFailed"
        :current-page="pagination.page"
        :page-size="pagination.limit"
        :page-sizes="[10, 20, 50, 100]"
        :total="pagination.total"
        :disabled="busy"
        layout="total, sizes, prev, pager, next"
        @update:current-page="loadConfigList($event)"
        @update:page-size="loadConfigList(1, $event)"
      />
    </el-card>

    <el-dialog
      v-model="dialogVisible"
      :title="editing ? t('editConfig') : $t('新增配置')"
      width="min(640px, 95vw)"
      destroy-on-close
      :close-on-click-modal="false"
      :show-close="!saving"
      :close-on-press-escape="!saving"
      @closed="discardDraft"
    >
      <el-form
        :model="draft"
        :disabled="saving"
        label-width="130px"
        @submit.prevent="handleSubmit"
      >
        <el-form-item
          :label="t('configName')"
          prop="name"
          :error="errors.name"
        >
          <el-input
            v-model="draft.name"
            maxlength="100"
            :placeholder="$t('请输入配置名称')"
          />
        </el-form-item>

        <el-form-item
          :label="t('provider')"
          prop="provider"
          :error="errors.provider"
        >
          <el-select
            v-model="draft.provider"
            :disabled="editing"
            :placeholder="$t('请选择服务商')"
            style="width:100%"
            @change="handleProviderChange"
          >
            <el-option
              v-for="(provider, code) in providers"
              :key="code"
              :label="provider.label"
              :value="code"
            />
          </el-select>
          <div class="form-tip">
            {{ editing ? t('providerLocked') : t('firstDefault') }}
          </div>
        </el-form-item>

        <template v-if="isCloud">
          <el-alert
            :title="t('cloudScope')"
            type="warning"
            :closable="false"
          />
          <el-form-item
            label="Access Key"
            prop="access_key"
            :error="errors.access_key"
          >
            <el-input
              v-model="draft.access_key"
              type="password"
              autocomplete="new-password"
              :placeholder="editing ? t('keepKey') : $t('请输入 Access Key')"
            />
          </el-form-item>

          <el-form-item
            label="Secret Key"
            prop="secret_key"
            :error="errors.secret_key"
          >
            <el-input
              v-model="draft.secret_key"
              type="password"
              autocomplete="new-password"
              :placeholder="editing ? t('keepKey') : $t('请输入 Secret Key')"
            />
          </el-form-item>

          <el-form-item
            :label="t('bucket')"
            prop="bucket"
            :error="errors.bucket"
          >
            <el-input
              v-model="draft.bucket"
              maxlength="100"
              :placeholder="$t('请输入存储桶名称')"
            />
          </el-form-item>

          <el-form-item
            v-if="draft.provider === 'qiniu'"
            :label="t('region')"
            prop="region"
            :error="errors.region"
          >
            <el-input
              v-model="draft.region"
              placeholder="z0 / z1 / z2 / na0 / as0"
            />
            <div class="form-tip">
              {{ t('qiniuRegion') }}
            </div>
          </el-form-item>
        </template>

        <el-form-item
          v-if="draft.provider === 'local'"
          :label="t('directory')"
          prop="endpoint"
          :error="errors.endpoint"
        >
          <el-input
            v-model="draft.endpoint"
            maxlength="500"
            :placeholder="t('serverDefault')"
          />
        </el-form-item>

        <el-form-item
          v-if="draft.provider"
          :label="isCloud ? t('publicDomain') : t('publicPrefix')"
          prop="domain"
          :error="errors.domain"
        >
          <el-input
            v-model="draft.domain"
            maxlength="500"
            :placeholder="isCloud ? t('domainHint') : t('serverDefault')"
          />
          <div
            v-if="draft.provider === 'qiniu'"
            class="form-tip"
          >
            {{ t('qiniuDomain') }}
          </div>
          <div
            v-else-if="!isCloud"
            class="form-tip"
          >
            {{ t('localDefaults') }}
          </div>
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
          :disabled="!hasChanges"
          @click="handleSubmit"
        >
          {{ $t('确定') }}
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { ref, reactive, computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage, ElMessageBox } from 'element-plus'
import { getObsConfigList, createObsConfig, updateObsConfig, deleteObsConfig, testObsConnection, setDefaultObsConfig } from '@/api/obs'
import { isUserReportedError } from '@/utils/errorReporting'

const { t: translate } = useI18n({ useScope: 'global' })
const { t } = useI18n({
  useScope: 'local',
  messages: {
    zh: {
      configName: () => '配置名称',
      editConfig: () => '编辑配置',
      provider: () => '服务商',
      location: () => '存储位置',
      publicPrefix: () => '访问前缀',
      defaultConfig: () => '默认',
      ineffective: () => '未生效',
      setDefault: () => '设为默认',
      deleteConfig: () => '确定要删除该配置吗？',
      local: () => '本地存储',
      aliyun: () => '阿里云 OSS',
      qiniu: () => '七牛云',
      tencent: () => '腾讯云 COS',
      storageScope: () => '素材上传和渠道媒体转存目前只支持本地存储。设为云存储后，这两项云端上传会失败。访客直传仅支持默认的七牛云配置。',
      cloudScope: () => '云端检查只核对 Access Key、Secret Key 和存储桶是否已填写，不会连接云服务或试传文件。',
      firstDefault: () => '首条配置会自动设为默认。',
      providerLocked: () => '如需更换服务商，请新增配置。',
      directory: () => '本地存储目录',
      serverDefault: () => '使用服务器默认值',
      localDefaults: () => '新增时留空使用服务器默认值。自定义目录和前缀需与服务器的文件访问设置一致。',
      invalidDirectory: () => '请输入本地存储目录，不能使用网址、网络路径或当前目录及其上级。',
      keepKey: () => '留空保留原值',
      bucket: () => '存储桶',
      region: () => '存储区域',
      qiniuRegion: () => '访客直传使用此区域，未指定时使用 z2。',
      invalidRegion: () => '请输入 z0、z1、z2、na0 或 as0。',
      publicDomain: () => '公开域名',
      domainHint: () => '域名或 HTTPS 地址',
      qiniuDomain: () => '访客直传需要公开域名。请填写域名或 HTTPS 地址，不带路径、端口、参数或凭据。',
      invalidDomain: () => '请输入域名或 HTTPS 地址，不带路径、端口、参数或凭据。',
      cannotClear: () => '不支持清空已保存的值，请填写替换值或恢复原值。',
      testWrite: () => '测试写入',
      checkFields: () => '检查配置',
      writeSuccess: () => '本地目录写入测试成功',
      checkSuccess: () => '云端必填项已填写，未验证云端连接或上传能力。',
      writeFailed: () => '本地目录写入测试失败',
      checkFailed: () => '云端配置检查失败'
    },
    en: {
      configName: () => 'Configuration name',
      editConfig: () => 'Edit configuration',
      provider: () => 'Provider',
      location: () => 'Storage location',
      publicPrefix: () => 'Public URL prefix',
      defaultConfig: () => 'Default',
      ineffective: () => 'Not in use',
      setDefault: () => 'Set as default',
      deleteConfig: () => 'Delete this configuration?',
      local: () => 'Local storage',
      aliyun: () => 'Alibaba OSS',
      qiniu: () => 'Qiniu',
      tencent: () => 'Tencent COS',
      storageScope: () => 'Asset uploads and channel media storage require local storage. Both will fail with a cloud default. Direct visitor uploads require Qiniu as the default.',
      cloudScope: () => 'This check only verifies that Access Key, Secret Key and bucket are filled in. It does not connect to the provider or upload a file.',
      firstDefault: () => 'The first configuration becomes the default automatically.',
      providerLocked: () => 'To change providers, create a new configuration.',
      directory: () => 'Local directory',
      serverDefault: () => 'Server default',
      localDefaults: () => 'Leave blank on creation to use server defaults. Custom paths must match the server’s file hosting settings.',
      invalidDirectory: () => 'Enter a local storage directory. URLs, network paths and the current or parent directory are not allowed.',
      keepKey: () => 'Leave blank to keep the current value',
      bucket: () => 'Bucket',
      region: () => 'Region',
      qiniuRegion: () => 'Direct visitor uploads use this region, defaulting to z2.',
      invalidRegion: () => 'Enter z0, z1, z2, na0 or as0.',
      publicDomain: () => 'Public domain',
      domainHint: () => 'Domain or HTTPS URL',
      qiniuDomain: () => 'Direct visitor uploads require a domain or HTTPS URL without a path, port, parameters or credentials.',
      invalidDomain: () => 'Enter a domain or HTTPS URL without a path, port, parameters or credentials.',
      cannotClear: () => 'Saved values cannot be cleared. Enter a replacement or restore the original value.',
      testWrite: () => 'Test write',
      checkFields: () => 'Check fields',
      writeSuccess: () => 'Local directory write test passed.',
      checkSuccess: () => 'Required fields are present. Cloud connectivity and uploads were not tested.',
      writeFailed: () => 'Local directory write test failed.',
      checkFailed: () => 'Cloud configuration check failed.'
    }
  }
})

const providers = computed(() => ({
  local: { label: t('local'), type: 'info' },
  aliyun: { label: t('aliyun'), type: 'primary' },
  qiniu: { label: t('qiniu'), type: 'warning' },
  tencent: { label: t('tencent'), type: 'success' },
  aws: { label: 'AWS S3', type: 'info' }
}))
const statuses = computed(() => ({
  active: { label: translate('启用'), type: 'success' },
  disabled: { label: translate('禁用'), type: 'danger' },
  inactive: { label: translate('禁用'), type: 'danger' },
  error: { label: translate('错误'), type: 'warning' }
}))

const loading = ref(false)
const loadFailed = ref(false)
const saving = ref(false)
const actionPending = ref(false)
const busy = computed(() => loading.value || saving.value || actionPending.value)
const configList = ref([])
const pagination = reactive({ page: 1, limit: 10, total: 0 })
const dialogVisible = ref(false)
const original = ref(null)
const editing = computed(() => original.value !== null)
const submitted = ref(false)
let listRequest = 0

function configFields(row = {}) {
  return {
    name: row.name ?? '',
    provider: row.provider ?? '',
    endpoint: row.provider === 'local' ? row.endpoint ?? '' : '',
    domain: row.domain ?? '',
    bucket: row.provider === 'local' ? '' : row.bucket ?? '',
    region: row.provider === 'qiniu' ? row.region ?? '' : ''
  }
}

function newDraft(row) {
  return { ...configFields(row), access_key: '', secret_key: '' }
}

const draft = ref(newDraft())
const isCloud = computed(() => Boolean(draft.value.provider) && draft.value.provider !== 'local')

function openDraft(row) {
  if (busy.value || loadFailed.value) return
  original.value = row ?? null
  draft.value = newDraft(row)
  submitted.value = false
  dialogVisible.value = true
}

function handleProviderChange(provider) {
  if (editing.value) return
  draft.value = newDraft({ name: draft.value.name, provider })
  submitted.value = false
}

function discardDraft() {
  if (dialogVisible.value) return
  original.value = null
  draft.value = newDraft()
  submitted.value = false
}

const changes = computed(() => {
  const { provider } = draft.value
  const fields = ['name', 'domain']
  if (provider === 'local') fields.push('endpoint')
  if (isCloud.value) fields.push('bucket', 'access_key', 'secret_key')
  if (provider === 'qiniu') fields.push('region')
  const payload = editing.value ? {} : { provider }
  for (const field of fields) {
    const value = draft.value[field].trim()
    const previous = original.value?.[field] ?? ''
    if (value !== previous.trim()) payload[field] = value
  }
  return payload
})
const hasChanges = computed(() => Object.keys(changes.value).length > 0)

function validPublicDomain(domain) {
  if (/[\s\\?#@]/.test(domain)) return false
  try {
    const url = new URL(domain.includes('://') ? domain : `https://${domain}`)
    return url.protocol === 'https:' && !url.port && url.pathname === '/' &&
      url.hostname === domain.replace(/^https:\/\//, '').replace(/\/$/, '').toLowerCase()
  } catch {
    return false
  }
}

const errors = computed(() => {
  const invalid = {}
  if (!submitted.value) return invalid
  const { provider, name, bucket, access_key, secret_key } = draft.value
  const { endpoint, domain, region } = changes.value
  if (!name.trim()) invalid.name = translate('请输入配置名称')
  if (!Object.hasOwn(providers.value, provider)) invalid.provider = translate('请选择服务商')
  if (isCloud.value && !editing.value) {
    if (!access_key.trim()) invalid.access_key = translate('请输入 Access Key')
    if (!secret_key.trim()) invalid.secret_key = translate('请输入 Secret Key')
    if (!bucket.trim()) invalid.bucket = translate('请输入存储桶名称')
  }
  if (endpoint && (endpoint.includes('://') || /^(?:\/\/|\\\\|\.\.?\/?$|\.\.\/)/.test(endpoint))) {
    invalid.endpoint = t('invalidDirectory')
  }
  if (region && !['z0', 'z1', 'z2', 'na0', 'as0'].includes(region.toLowerCase())) invalid.region = t('invalidRegion')
  if (isCloud.value && domain && !validPublicDomain(domain)) invalid.domain = t('invalidDomain')
  if (editing.value) {
    for (const [field, value] of Object.entries(changes.value)) {
      if (!value) invalid[field] = t('cannotClear')
    }
  }
  return invalid
})

async function loadConfigList(page = pagination.page, limit = pagination.limit) {
  const request = ++listRequest
  pagination.page = page
  pagination.limit = limit
  loading.value = true
  loadFailed.value = false
  try {
    const response = await getObsConfigList({ page, limit })
    if (request !== listRequest) return
    const { list, total } = response
    if (!Array.isArray(list) || !Number.isSafeInteger(total) || total < 0 || list.some(row => !row?.id)) {
      throw new Error(translate('获取配置列表失败'))
    }
    const lastPage = Math.max(1, Math.ceil(total / limit))
    if (page > lastPage) return loadConfigList(lastPage, limit)
    pagination.total = total
    configList.value = list.map(row => ({
      id: row.id, status: row.status, is_default: row.is_default, ...configFields(row)
    }))
  } catch {
    if (request !== listRequest) return
    configList.value = []
    pagination.total = 0
    loadFailed.value = true
  } finally {
    if (request === listRequest) loading.value = false
  }
}

async function handleTest(row) {
  if (busy.value) return
  const local = row.provider === 'local'
  actionPending.value = true
  try {
    await testObsConnection(row.id)
    ElMessage.success(local ? t('writeSuccess') : t('checkSuccess'))
  } catch (error) {
    if (!isUserReportedError(error)) ElMessage.error(local ? t('writeFailed') : t('checkFailed'))
  } finally {
    actionPending.value = false
  }
}

const canSetDefault = row => row.is_default === false && row.status === 'active'

async function handleSetDefault(row) {
  if (busy.value || !canSetDefault(row)) return
  actionPending.value = true
  try {
    await setDefaultObsConfig(row.id)
    ElMessage.success(translate('设置默认配置成功'))
    await loadConfigList()
  } catch (error) {
    if (!isUserReportedError(error)) ElMessage.error(translate('设置默认配置失败'))
  } finally {
    actionPending.value = false
  }
}

async function handleDelete(row) {
  if (busy.value || row.is_default !== false) return
  actionPending.value = true
  try {
    await ElMessageBox.confirm(t('deleteConfig'), translate('确认删除'), { type: 'warning' })
    await deleteObsConfig(row.id)
    ElMessage.success(translate('删除成功'))
    const page = pagination.page
    await loadConfigList(configList.value.length === 1 && page > 1 ? page - 1 : page)
  } catch (error) {
    if (!isUserReportedError(error)) ElMessage.error(translate('删除失败'))
  } finally {
    actionPending.value = false
  }
}

async function handleSubmit() {
  if (busy.value || !dialogVisible.value || !hasChanges.value) return
  submitted.value = true
  if (Object.keys(errors.value).length) return
  saving.value = true
  const page = editing.value ? pagination.page : 1
  try {
    if (editing.value) {
      await updateObsConfig(original.value.id, changes.value)
      ElMessage.success(translate('更新成功'))
    } else {
      await createObsConfig(changes.value)
      ElMessage.success(translate('创建成功'))
    }
    dialogVisible.value = false
    await loadConfigList(page)
  } catch (error) {
    if (!isUserReportedError(error)) ElMessage.error(translate('保存失败'))
  } finally {
    saving.value = false
  }
}

onMounted(() => loadConfigList())
</script>

<style scoped>
.obs-config {
  padding: 20px;
}
.card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
.el-alert {
  margin-bottom: 16px;
}
.el-pagination {
  margin-top: 16px;
  flex-wrap: wrap;
  justify-content: flex-end;
}
.form-tip {
  margin-top: 5px;
  font-size: 12px;
  color: var(--el-text-color-regular);
  line-height: 1.5;
}
.muted {
  color: #c0c4cc;
}
</style>
