<template>
  <div class="bulk-messaging">
    <el-card>
      <template #header>
        <div class="card-header">
          <span>{{ $t('批量消息发送') }}</span>
        </div>
      </template>

      <el-tabs v-model="activeTab">
        <el-tab-pane
          label="发送消息"
          name="send"
        >
          <el-form
            ref="sendFormRef"
            :model="sendForm"
            :rules="sendRules"
            label-width="120px"
          >
            <el-row :gutter="20">
              <el-col :span="12">
                <el-form-item
                  label="消息模板"
                  prop="templateId"
                >
                  <el-select 
                    v-model="sendForm.templateId" 
                    placeholder="请选择消息模板"
                    style="width: 100%"
                  >
                    <el-option
                      v-for="template in templates"
                      :key="template.id"
                      :label="template.name"
                      :value="template.id"
                    />
                  </el-select>
                </el-form-item>
              </el-col>
              <el-col :span="12">
                <el-form-item
                  label="发送账号"
                  prop="accountId"
                >
                  <el-select 
                    v-model="sendForm.accountId" 
                    placeholder="请选择WhatsApp账号"
                    style="width: 100%"
                  >
                    <el-option
                      v-for="account in accounts"
                      :key="account.id"
                      :label="account.name"
                      :value="account.id"
                    />
                  </el-select>
                </el-form-item>
              </el-col>
            </el-row>

            <el-form-item
              label="目标线索"
              prop="leadIds"
            >
              <el-transfer
                :model-value="sendForm.leadIds"
                :validate-event="false"
                filterable
                filter-placeholder="请输入线索姓名或电话"
                :data="transferData"
                :titles="['所有线索', '已选择']"
                :button-texts="['移除', '添加']"
                style="width: 100%"
                @update:model-value="selectRecipients"
              />
            </el-form-item>

            <el-form-item
              v-if="selectedRecipients.length"
              :label="$t('bulkLeadHandoff.recipients')"
              data-testid="bulk-recipients"
            >
              <ul>
                <li
                  v-for="recipient in selectedRecipients"
                  :key="recipient.id"
                >
                  {{ recipient.name }} ({{ recipient.phone }})
                </li>
              </ul>
            </el-form-item>

            <el-form-item label="消息预览">
              <el-card
                shadow="never"
                class="preview-card"
              >
                <iframe
                  class="preview-document"
                  :srcdoc="renderedContent"
                  sandbox=""
                  referrerpolicy="no-referrer"
                  title="消息预览"
                />
              </el-card>
            </el-form-item>

            <el-form-item label="计划发送时间">
              <el-date-picker
                v-model="sendForm.scheduleAt"
                type="datetime"
                placeholder="选择发送时间，为空则立即发送"
                format="YYYY-MM-DD HH:mm:ss"
                value-format="YYYY-MM-DD HH:mm:ss"
              />
            </el-form-item>

            <el-form-item>
              <el-button 
                type="primary" 
                :loading="sending" 
                :disabled="!canSend"
                @click="handleSend"
              >
                {{ sendForm.scheduleAt ? '计划发送' : '立即发送' }}
              </el-button>
              <el-button @click="resetForm">
                重置
              </el-button>
            </el-form-item>
          </el-form>
        </el-tab-pane>

        <el-tab-pane
          label="消息模板"
          name="templates"
        >
          <div style="margin-bottom: 20px;">
            <el-button
              type="primary"
              @click="openTemplateDialog()"
            >
              {{ bulkText('create') }}
            </el-button>
          </div>

          <el-table
            v-loading="templateLoading"
            :data="templates"
            style="width: 100%"
          >
            <el-table-column
              prop="name"
              label="模板名称"
              width="200"
            />
            <el-table-column
              prop="content"
              label="模板内容"
              show-overflow-tooltip
            />
            <el-table-column
              prop="category"
              label="分类"
              width="120"
            />
            <el-table-column
              prop="isActive"
              label="状态"
              width="100"
            >
              <template #default="{ row }">
                <el-tag :type="row.isActive ? 'success' : 'danger'">
                  {{ row.isActive ? '启用' : '禁用' }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column
              prop="updatedAt"
              label="更新时间"
              width="180"
            >
              <template #default="{ row }">
                {{ fmtTime(row.updatedAt) }}
              </template>
            </el-table-column>
            <el-table-column
              label="操作"
              width="200"
            >
              <template #default="{ row }">
                <el-button
                  size="small"
                  @click="openTemplateDialog(row)"
                >
                  编辑
                </el-button>
                <el-button
                  size="small"
                  type="danger"
                  @click="deleteTemplate(row)"
                >
                  删除
                </el-button>
              </template>
            </el-table-column>
          </el-table>

          <el-pagination
            v-if="templatePagination.total > 0"
            class="pagination"
            :current-page="templatePagination.currentPage"
            :page-sizes="[10, 20, 50, 100]"
            :page-size="templatePagination.pageSize"
            layout="total, sizes, prev, pager, next, jumper"
            :total="templatePagination.total"
            @size-change="handleTemplateSizeChange"
            @current-change="handleTemplateCurrentChange"
          />
        </el-tab-pane>

        <el-tab-pane
          label="发送记录"
          name="records"
        >
          <el-table
            v-loading="recordLoading"
            :data="sendRecords"
            style="width: 100%"
          >
            <el-table-column
              prop="templateName"
              label="模板名称"
              width="200"
            />
            <el-table-column
              prop="totalCount"
              label="总数量"
              width="100"
            />
            <el-table-column
              prop="sentCount"
              label="已发送"
              width="100"
            />
            <el-table-column
              prop="failedCount"
              label="失败"
              width="100"
            >
              <template #default="{ row }">
                <el-tag :type="row.failedCount > 0 ? 'danger' : 'success'">
                  {{ row.failedCount }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column
              prop="status"
              label="状态"
              width="120"
            >
              <template #default="{ row }">
                <el-tag :type="getStatusType(row.status)">
                  {{ getStatusText(row.status) }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column
              prop="createdAt"
              label="创建时间"
              width="180"
            >
              <template #default="{ row }">
                {{ fmtTime(row.createdAt) }}
              </template>
            </el-table-column>
            <el-table-column
              label="操作"
              width="150"
            >
              <template #default="{ row }">
                <el-button
                  size="small"
                  @click="viewRecordDetails(row)"
                >
                  详情
                </el-button>
              </template>
            </el-table-column>
          </el-table>

          <el-pagination
            v-if="recordPagination.total > 0"
            class="pagination"
            :current-page="recordPagination.currentPage"
            :page-sizes="[10, 20, 50, 100]"
            :page-size="recordPagination.pageSize"
            layout="total, sizes, prev, pager, next, jumper"
            :total="recordPagination.total"
            @size-change="handleRecordSizeChange"
            @current-change="handleRecordCurrentChange"
          />
        </el-tab-pane>
      </el-tabs>
    </el-card>

    <el-dialog
      v-model="showTemplateDialog"
      :title="editingTemplateId === null ? bulkText('create') : bulkText('edit')"
      :close-on-click-modal="!savingTemplate"
      :close-on-press-escape="!savingTemplate"
      :show-close="!savingTemplate"
      width="60%"
    >
      <el-form
        ref="templateFormRef"
        :model="templateForm"
        :rules="templateRules"
        :disabled="savingTemplate"
        label-width="100px"
      >
        <el-form-item
          label="模板名称"
          prop="name"
        >
          <el-input
            v-model="templateForm.name"
            placeholder="请输入模板名称"
          />
        </el-form-item>
        <el-form-item
          label="消息内容"
          prop="content"
        >
          <el-input 
            v-model="templateForm.content" 
            type="textarea" 
            :rows="6"
            placeholder="请输入消息内容，可使用变量如：{{name}}、{{company}}等"
            maxlength="4096"
            show-word-limit
          />
          <div class="template-help">
            <p><strong>可用变量：</strong></p>
            <ul v-pre>
              <li><code>{{name}}</code> - 姓名</li>
              <li><code>{{phone}}</code> - 手机号</li>
              <li><code>{{email}}</code> - 邮箱</li>
              <li><code>{{company}}</code> - 公司</li>
              <li><code>{{source}}</code> - 来源</li>
            </ul>
          </div>
        </el-form-item>
        <el-form-item
          label="分类"
          prop="category"
        >
          <el-select
            v-model="templateForm.category"
            placeholder="请选择分类"
          >
            <el-option
              label="营销推广"
              value="marketing"
            />
            <el-option
              label="客户服务"
              value="customer_service"
            />
            <el-option
              label="活动通知"
              value="notification"
            />
            <el-option
              label="产品介绍"
              value="product"
            />
          </el-select>
        </el-form-item>
        <el-form-item
          label="状态"
          prop="isActive"
        >
          <el-switch
            v-model="templateForm.isActive"
            active-text="启用"
            inactive-text="禁用"
          />
        </el-form-item>
        <el-form-item label="描述">
          <el-input 
            v-model="templateForm.description" 
            type="textarea" 
            :rows="3"
            placeholder="请输入模板描述"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <span class="dialog-footer">
          <el-button
            :disabled="savingTemplate"
            @click="showTemplateDialog = false"
          >取消</el-button>
          <el-button
            type="primary"
            :loading="savingTemplate"
            @click="saveTemplate"
          >确定</el-button>
        </span>
      </template>
    </el-dialog>
    <el-dialog
      v-model="showSendConfirmation"
      :title="$t('bulkLeadHandoff.confirmTitle')"
      width="min(560px, 95vw)"
      :close-on-click-modal="false"
      :close-on-press-escape="!sending"
      :show-close="!sending"
      @closed="sendDraft = null"
    >
      <div
        v-if="sendDraft"
        data-testid="bulk-send-confirmation"
      >
        <p>{{ $t('bulkLeadHandoff.confirmHint') }}</p>
        <p>{{ $t('bulkLeadHandoff.template') }}: {{ templates.find(template => template.id === sendDraft.form.templateId)?.name }}</p>
        <p>{{ $t('bulkLeadHandoff.account') }}: {{ accounts.find(account => account.id === sendDraft.form.accountId)?.name }}</p>
        <ul>
          <li
            v-for="recipient in sendDraft.recipients"
            :key="recipient.id"
          >
            {{ recipient.name }} ({{ recipient.phone }})
          </li>
        </ul>
      </div>
      <template #footer>
        <el-button
          data-testid="bulk-cancel-send"
          :disabled="sending"
          @click="showSendConfirmation = false"
        >
          {{ $t('bulkLeadHandoff.cancel') }}
        </el-button>
        <el-button
          type="primary"
          data-testid="bulk-confirm-send"
          :loading="sending"
          @click="confirmSend"
        >
          {{ $t('bulkLeadHandoff.confirm') }}
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import i18n from '@/i18n'

import { ref, reactive, computed, onMounted, onBeforeUnmount, inject, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { routeLocationKey } from 'vue-router'
import { useUserStore } from '@/stores/user'
import { fetchBulkLeads, leadSelectionScope, takeLeadSelection } from '@/utils/bulkLeadSelection'
import { ElMessage, ElMessageBox } from 'element-plus'
import DOMPurify from 'dompurify';
import * as bulkMessagingApi from '@/api/bulkMessaging'
import * as clueApi from '@/api/clue'
import * as whatsappApi from '@/api/whatsapp'
import { toList } from '@/utils/list'
import { fmtTime } from '@/utils/time'

const { t: bulkText } = useI18n({
  useScope: 'local',
  messages: {
    zh: { missingPhone: () => '无可用手机号', create: () => '新建模板', edit: () => '编辑模板' },
    en: { missingPhone: () => 'No valid phone number', create: () => 'New template', edit: () => 'Edit template' },
    ja: { missingPhone: () => '有効な電話番号なし', create: () => 'テンプレートを作成', edit: () => 'テンプレートを編集' },
    ar: { missingPhone: () => 'لا يوجد رقم هاتف صالح', create: () => 'قالب جديد', edit: () => 'تعديل القالب' },
    es: { missingPhone: () => 'Sin teléfono válido', create: () => 'Nueva plantilla', edit: () => 'Editar plantilla' },
    fr: { missingPhone: () => 'Aucun numéro valide', create: () => 'Nouveau modèle', edit: () => 'Modifier le modèle' },
    de: { missingPhone: () => 'Keine gültige Telefonnummer', create: () => 'Neue Vorlage', edit: () => 'Vorlage bearbeiten' },
    ru: { missingPhone: () => 'Нет действительного номера', create: () => 'Новый шаблон', edit: () => 'Изменить шаблон' },
    pt: { missingPhone: () => 'Sem telefone válido', create: () => 'Novo modelo', edit: () => 'Editar modelo' },
  },
})
const activeTab = ref('send')
const sending = ref(false)
const templateLoading = ref(false)
const recordLoading = ref(false)
const showTemplateDialog = ref(false)
const editingTemplateId = ref(null)
const savingTemplate = ref(false)
const sendFormRef = ref()
const templateFormRef = ref()
const route = inject(routeLocationKey, null)
const userStore = route ? useUserStore() : null
const showSendConfirmation = ref(false)
const sendDraft = ref(null)
const preparingSend = ref(false)
let loadGeneration = 0
onBeforeUnmount(() => { loadGeneration++ })

const sendForm = reactive({
  templateId: '',
  accountId: '',
  leadIds: [],
  scheduleAt: null
});

const sendRules = {
  templateId: [{ required: true, message: i18n.global.t('请选择消息模板'), trigger: 'change' }],
  accountId: [{ required: true, message: i18n.global.t('请选择WhatsApp账号'), trigger: 'change' }],
  leadIds: [{ type: 'array', required: true, min: 1, message: i18n.global.t('请选择目标线索'), trigger: 'change' }]
}

const templateFields = (row = {}) => ({
  name: row.name ?? '',
  content: row.content ?? '',
  category: row.category ?? 'marketing',
  isActive: row.isActive ?? true,
  description: row.description ?? '',
})
const templateForm = ref(templateFields())

const templateRules = {
  name: [{ required: true, message: i18n.global.t('请输入模板名称'), trigger: 'blur' }],
  content: [{ required: true, message: i18n.global.t('请输入消息内容'), trigger: 'blur' }]
}

const templates = ref([]);
const accounts = ref([])
const allLeads = ref([])
const sendRecords = ref([])

const templatePagination = reactive({
  currentPage: 1,
  pageSize: 20,
  total: 0
});

const recordPagination = reactive({
  currentPage: 1,
  pageSize: 20,
  total: 0
})

const transferData = computed(() => {
  return allLeads.value.map(lead => ({
    key: lead.id,
    label: `${lead.name} (${lead.phone || bulkText('missingPhone')})`,
    disabled: !lead.phone
  }))
});

const recipientsById = computed(() => new Map(allLeads.value.filter(lead => lead.phone).map(lead => [lead.id, lead])))
const selectedRecipients = computed(() => sendForm.leadIds.map(id => recipientsById.value.get(id)).filter(Boolean))
const canSend = computed(() => {
  return !preparingSend.value && !sending.value && sendForm.templateId && sendForm.accountId &&
    sendForm.leadIds.length > 0 && selectedRecipients.value.length === sendForm.leadIds.length
})

function selectRecipients(ids) {
  if (ids.some(id => !recipientsById.value.has(id))) {
    ElMessage.warning(i18n.global.t('bulkLeadHandoff.unavailable'))
    return
  }
  sendForm.leadIds = ids
  sendFormRef.value?.clearValidate('leadIds')
}

onMounted(() => {
  loadTemplates()
  loadAccounts()
  loadSendRecords()
})

watch(() => route?.query.leadSelection, token => {
  const ids = token ? takeLeadSelection(token, userStore?.userInfo) : []
  resetForm()
  if (token) {
    if (!ids) ElMessage.warning(i18n.global.t('bulkLeadHandoff.unavailable'))
  }
  loadLeads(ids || [])
}, { immediate: true })

watch(() => leadSelectionScope(userStore?.userInfo), () => {
  resetForm()
  loadLeads()
})

const loadTemplates = async () => {
  try {
    templateLoading.value = true
    const response = await bulkMessagingApi.getTemplates()
    templates.value = toList(response).map(row => ({ ...row, isActive: row.is_active ?? row.isActive }))
  } catch {
    ElMessage.error(i18n.global.t('加载模板失败'))
  } finally {
    templateLoading.value = false
  }
}

const loadAccounts = async () => {
  try {
    const response = await whatsappApi.getAccounts({ limit: 100 })
    accounts.value = response || [];
  } catch {
    ElMessage.error(i18n.global.t('加载账号失败'))
  }
}

async function refreshLeads(selectedIds, isCurrent) {
  let firstPage
  const list = (page, limit) => {
    if (page !== 1) return clueApi.clueApi.list(page, limit)
    firstPage ??= clueApi.clueApi.list(page, limit)
    return firstPage
  }
  try {
    const leads = await fetchBulkLeads(list, selectedIds)
    if (!isCurrent()) return
    allLeads.value = leads
    return leads
  } catch (error) {
    if (!selectedIds.length || error?.message !== 'Selected leads unavailable') throw error
    const candidates = await fetchBulkLeads(list)
    if (!isCurrent()) return
    allLeads.value = candidates
    sendForm.leadIds = []
    showSendConfirmation.value = false
    sendDraft.value = null
    ElMessage.warning(i18n.global.t('bulkLeadHandoff.unavailable'))
  }
}

async function loadLeads(selectedIds = []) {
  const generation = ++loadGeneration
  const scope = leadSelectionScope(userStore?.userInfo)
  const isCurrent = () => generation === loadGeneration && scope === leadSelectionScope(userStore?.userInfo)
  allLeads.value = []
  try {
    const leads = await refreshLeads(selectedIds, isCurrent)
    if (leads && isCurrent()) sendForm.leadIds = [...selectedIds]
  } catch {
    if (!isCurrent()) return
    sendForm.leadIds = []
    ElMessage.error(i18n.global.t('加载线索失败'))
  }
}

const loadSendRecords = async () => {
  try {
    recordLoading.value = true
    const response = await bulkMessagingApi.getSendRecords({
      page: recordPagination.currentPage,
      limit: recordPagination.pageSize
    })
    sendRecords.value = toList(response);
  } catch {
    ElMessage.error(i18n.global.t('加载发送记录失败'))
  } finally {
    recordLoading.value = false
  }
}

const renderedContent = computed(() => {
  const template = templates.value.find(item => item.id === sendForm.templateId)
  if (!template?.content) return ''
  const rawHtml = template.content
    .replace('{{name}}', '张三')
    .replace('{{phone}}', '13800138000')
    .replace('{{email}}', 'zhangsan@example.com')
    .replace('{{company}}', '示例公司')
    .replace('{{source}}', '网站注册')
  return DOMPurify.sanitize(rawHtml, { USE_PROFILES: { html: true } })
})

const handleSend = async () => {
  if (!canSend.value) return
  preparingSend.value = true
  try {
    await sendFormRef.value.validate()
    const form = JSON.parse(JSON.stringify(sendForm))
    const scope = leadSelectionScope(userStore?.userInfo)
    const generation = loadGeneration
    if (!scope) throw new Error('Missing user scope')
    const isCurrent = () => generation === loadGeneration && scope === leadSelectionScope(userStore?.userInfo) &&
      JSON.stringify(form) === JSON.stringify(sendForm)
    const live = await refreshLeads(form.leadIds, isCurrent)
    if (!live || !isCurrent()) return
    sendDraft.value = { form, scope, recipients: form.leadIds.map(id => live.find(lead => lead.id === id)) }
    showSendConfirmation.value = true
  } catch {
    ElMessage.error(i18n.global.t('bulkLeadHandoff.unavailable'))
  } finally {
    preparingSend.value = false
  }
}

const confirmSend = async () => {
  const draft = sendDraft.value
  if (sending.value || !showSendConfirmation.value || !draft) return
  if (draft.scope !== leadSelectionScope(userStore?.userInfo) || JSON.stringify(draft.form) !== JSON.stringify(sendForm)) {
    showSendConfirmation.value = false
    ElMessage.warning(i18n.global.t('bulkLeadHandoff.unavailable'))
    return
  }
  try {
    sending.value = true
    const generation = loadGeneration
    const isCurrent = () => generation === loadGeneration && showSendConfirmation.value &&
      draft.scope === leadSelectionScope(userStore?.userInfo) && JSON.stringify(draft.form) === JSON.stringify(sendForm)
    const live = await refreshLeads(draft.form.leadIds, isCurrent)
    if (!live || !isCurrent()) return
    const recipients = draft.form.leadIds.map(id => live.find(lead => lead.id === id))
    const identity = list => list.map(({ id, name, phone }) => [id, name, phone])
    if (JSON.stringify(identity(recipients)) !== JSON.stringify(identity(draft.recipients))) {
      sendDraft.value = { ...draft, recipients }
      ElMessage.warning(i18n.global.t('bulkLeadHandoff.changed'))
      return
    }
    const response = await bulkMessagingApi.sendBulkMessage(draft.form)
    
    ElMessage.success(response.message || '消息已添加到发送队列')
    
    resetForm();
  } catch {
    ElMessage.error(i18n.global.t('发送失败'))
  } finally {
    sending.value = false
  }
}

function resetForm() {
  loadGeneration++
  showSendConfirmation.value = false
  sendDraft.value = null
  sendFormRef.value?.resetFields()
  sendForm.scheduleAt = null
}

const openTemplateDialog = (row) => {
  if (savingTemplate.value) return
  if (row && !row.id) {
    ElMessage.error(i18n.global.t('操作失败'))
    return
  }
  editingTemplateId.value = row?.id ?? null
  templateForm.value = templateFields(row)
  templateFormRef.value?.clearValidate()
  showTemplateDialog.value = true
}

const deleteTemplate = async (row) => {
  try {
    await ElMessageBox.confirm(`确定要删除模板 "${row.name}" 吗？`, '确认删除', {
      confirmButtonText: '确定',
      cancelButtonText: '取消',
      type: 'warning'
    })
    
    await bulkMessagingApi.deleteTemplate(row.id)
    ElMessage.success(i18n.global.t('模板删除成功'))
    loadTemplates()
  } catch {
    return
  }
}

const saveTemplate = async () => {
  if (savingTemplate.value || !showTemplateDialog.value) return
  savingTemplate.value = true
  try {
    if (!await templateFormRef.value.validate().catch(() => false)) return
    const fields = { ...templateForm.value }
    if (editingTemplateId.value !== null) {
      await bulkMessagingApi.updateTemplate(editingTemplateId.value, fields)
      ElMessage.success(i18n.global.t('模板更新成功'))
    } else {
      await bulkMessagingApi.createTemplate(fields)
      ElMessage.success(i18n.global.t('模板创建成功'))
    }
    showTemplateDialog.value = false
    loadTemplates()
  } catch {
    ElMessage.error(i18n.global.t('操作失败'))
  } finally {
    savingTemplate.value = false
  }
}

const viewRecordDetails = (row) => {
  ElMessageBox.alert(DOMPurify.sanitize(`
    <div style="text-align: left;">
      <p><strong>模板名称:</strong> ${row.templateName}</p>
      <p><strong>总数量:</strong> ${row.totalCount}</p>
      <p><strong>已发送:</strong> ${row.sentCount}</p>
      <p><strong>失败:</strong> ${row.failedCount}</p>
      <p><strong>状态:</strong> ${getStatusText(row.status)}</p>
      <p><strong>创建时间:</strong> ${row.createdAt}</p>
    </div>
  `), '发送记录详情', {
    dangerouslyUseHTMLString: true,
    customClass: 'record-detail-box'
  });
}

const getStatusType = (status) => {
  switch (status) {
    case 'completed': return 'success'
    case 'timeout': return 'warning'
    case 'failed': return 'danger'
    case 'pending': return 'info'
    default: return 'info'
  }
}

const getStatusText = (status) => {
  switch (status) {
    case 'completed': return '已完成'
    case 'timeout': return '已超时'
    case 'failed': return '失败'
    case 'pending': return '待发送'
    default: return status
  }
}

const handleTemplateSizeChange = (val) => {
  templatePagination.pageSize = val
  loadTemplates()
}

const handleTemplateCurrentChange = (val) => {
  templatePagination.currentPage = val
  loadTemplates()
}

const handleRecordSizeChange = (val) => {
  recordPagination.pageSize = val
  loadSendRecords()
}

const handleRecordCurrentChange = (val) => {
  recordPagination.currentPage = val
  loadSendRecords()
}
</script>

<style scoped>
.card-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
}

.pagination {
  margin-top: 20px;
  text-align: right;
}

.preview-card {
  background-color: #f5f5f5;
  padding: 15px;
  border-radius: 4px;
}

.preview-document {
  width: 100%;
  height: 240px;
  border: 0;
}

.template-help {
  margin-top: 10px;
  padding: 10px;
  background-color: #f0f9ff;
  border-radius: 4px;
}

.template-help ul {
  margin: 5px 0;
  padding-left: 20px;
}

.template-help code {
  background-color: #eee;
  padding: 2px 4px;
  border-radius: 3px;
  font-family: monospace;
}

:deep(.record-detail-box) {
  text-align: left;
}
</style>
