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
          :label="canManageDelivery ? $t('发送消息') : deliveryText('preview')"
          name="send"
        >
          <el-alert
            v-if="deliveryNotice"
            :title="deliveryNotice"
            type="warning"
            show-icon
            :closable="false"
          />
          <el-form
            label-width="120px"
            @submit.prevent
          >
            <el-form-item :label="$t('bulkLeadHandoff.template')">
              <el-select
                v-model="previewTemplateId"
                :placeholder="$t('请选择消息模板')"
                clearable
                :disabled="checking || submitting"
                :loading="templateLoading"
              >
                <el-option
                  v-for="template in activeTemplates"
                  :key="template.id"
                  :label="template.name"
                  :value="template.id"
                />
              </el-select>
            </el-form-item>
            <el-form-item
              v-if="canManageDelivery"
              :label="$t('bulkLeadHandoff.account')"
            >
              <el-select
                v-model="senderId"
                :placeholder="$t('请选择WhatsApp账号')"
                :loading="senderLoading"
                :disabled="checking || submitting"
                clearable
              >
                <el-option
                  v-for="sender in senders"
                  :key="sender.id"
                  :label="`${sender.name} (${sender.phone_id})`"
                  :value="sender.id"
                />
              </el-select>
              <el-button
                v-if="!senders.length && !senderLoading"
                @click="loadSenders"
              >
                {{ $t('刷新') }}
              </el-button>
            </el-form-item>
            <el-form-item :label="$t('线索')">
              <el-transfer
                v-loading="leadLoading || checking || submitting"
                :model-value="selectedLeadIds"
                :validate-event="false"
                filterable
                :filter-placeholder="deliveryText('filterLeads')"
                :data="transferData"
                :titles="[deliveryText('loadedLeads'), deliveryText('selected')]"
                :button-texts="[deliveryText('remove'), $t('添加')]"
                style="width: 100%"
                @update:model-value="selectRecipients"
              />
            </el-form-item>

            <el-form-item
              v-if="selectedRecipients.length"
              :label="deliveryText('selected')"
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

            <el-form-item :label="deliveryText('example')">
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

            <el-form-item>
              <el-button
                v-if="canManageDelivery"
                type="primary"
                :disabled="!canSend"
                :loading="checking && !confirmation"
                @click="reviewDelivery"
              >
                {{ deliveryText('sendNow') }}
              </el-button>
              <el-button
                :disabled="checking || submitting"
                :loading="leadLoading"
                @click="loadLeads([...selectedLeadIds])"
              >
                {{ selectedLeadIds.length ? $t('bulkLeadHandoff.confirmTitle') : $t('刷新') }}
              </el-button>
              <el-button
                :disabled="submitting"
                @click="resetForm"
              >
                {{ $t('重置') }}
              </el-button>
            </el-form-item>
          </el-form>
        </el-tab-pane>

        <el-tab-pane
          :label="$t('bulkLeadHandoff.template')"
          name="templates"
        >
          <div style="margin-bottom: 20px;">
            <el-button
              v-if="userStore?.isAdmin"
              type="primary"
              @click="openTemplate()"
            >
              {{ deliveryText('createTemplate') }}
            </el-button>
            <el-button
              :loading="templateLoading"
              @click="loadTemplates"
            >
              {{ $t('刷新') }}
            </el-button>
          </div>

          <el-table
            v-loading="templateLoading"
            :data="pageTemplates"
            style="width: 100%"
          >
            <el-table-column
              prop="name"
              :label="$t('名称')"
              width="200"
            />
            <el-table-column
              prop="content"
              :label="deliveryText('content')"
              show-overflow-tooltip
            />
            <el-table-column
              prop="category"
              :label="$t('分类')"
              width="120"
            >
              <template #default="{ row }">
                {{ templateCategories[row.category] || row.category || '-' }}
              </template>
            </el-table-column>
            <el-table-column
              prop="is_active"
              :label="$t('状态')"
              width="100"
            >
              <template #default="{ row }">
                <el-tag :type="row.is_active ? 'success' : 'info'">
                  {{ row.is_active ? $t('启用') : $t('禁用') }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column
              prop="updated_at"
              :label="$t('更新时间')"
              width="180"
            >
              <template #default="{ row }">
                {{ fmtTime(row.updated_at) }}
              </template>
            </el-table-column>
            <el-table-column
              v-if="userStore?.isAdmin"
              :label="$t('操作')"
              width="200"
            >
              <template #default="{ row }">
                <el-button
                  size="small"
                  :disabled="!row.id"
                  @click="openTemplate(row)"
                >
                  {{ $t('编辑') }}
                </el-button>
                <el-button
                  size="small"
                  type="danger"
                  :disabled="!row.id"
                  @click="deleteTemplate(row)"
                >
                  {{ $t('删除') }}
                </el-button>
              </template>
            </el-table-column>
          </el-table>

          <el-pagination
            v-if="templates.length"
            class="pagination"
            :current-page="templatePagination.currentPage"
            :page-sizes="[10, 20, 50, 100]"
            :page-size="templatePagination.pageSize"
            layout="total, sizes, prev, pager, next, jumper"
            :total="templates.length"
            @size-change="handleTemplateSizeChange"
            @current-change="templatePagination.currentPage = $event"
          />
        </el-tab-pane>

        <el-tab-pane
          v-if="canReadHistory"
          :label="deliveryText('history')"
          name="records"
        >
          <el-button
            :loading="recordLoading"
            @click="loadSendRecords"
          >
            {{ $t('刷新') }}
          </el-button>
          <el-table
            v-loading="recordLoading"
            :data="sendRecords"
            style="width: 100%"
          >
            <el-table-column
              prop="queue_id"
              :label="deliveryText('queueId')"
              min-width="230"
            />
            <el-table-column
              prop="totalCount"
              :label="deliveryText('total')"
              width="100"
            />
            <el-table-column
              prop="sentCount"
              :label="$t('已发送条数')"
              width="100"
            />
            <el-table-column
              prop="failedCount"
              :label="$t('失败')"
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
              :label="$t('状态')"
              width="120"
            >
              <template #default="{ row }">
                <el-tag :type="recordStatusType(row)">
                  {{ getStatusText(row.status) }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column
              prop="createdAt"
              :label="$t('reachPipeline.createdAt')"
              width="180"
            >
              <template #default="{ row }">
                {{ fmtTime(row.createdAt) }}
              </template>
            </el-table-column>
            <el-table-column
              :label="$t('操作')"
              width="150"
            >
              <template #default="{ row }">
                <el-button
                  size="small"
                  @click="selectedRecord = row"
                >
                  {{ $t('详情') }}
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
      :model-value="!!confirmation"
      :title="$t('bulkLeadHandoff.confirmTitle')"
      width="min(600px, 95vw)"
      :close-on-click-modal="false"
      :close-on-press-escape="!submitting"
      :show-close="!submitting"
      @close="cancelConfirmation"
    >
      <div
        v-if="confirmation"
        data-testid="bulk-send-confirmation"
      >
        <p>{{ $t('bulkLeadHandoff.confirmHint') }}</p>
        <p>{{ $t('bulkLeadHandoff.account') }} · {{ confirmation.sender_name }} ({{ confirmation.sender_phone_id }})</p>
        <p>{{ $t('bulkLeadHandoff.template') }} · {{ confirmation.template_name }}</p>
        <ul class="confirmed-recipients">
          <li
            v-for="recipient in confirmation.recipients"
            :key="recipient.lead_id"
          >
            <strong>{{ recipient.name }} ({{ recipient.phone }})</strong>
            <p>{{ renderText(confirmation.template_content, recipient) }}</p>
          </li>
        </ul>
      </div>
      <template #footer>
        <el-button
          data-testid="bulk-cancel-send"
          :disabled="submitting"
          @click="cancelConfirmation"
        >
          {{ $t('bulkLeadHandoff.cancel') }}
        </el-button>
        <el-button
          type="primary"
          data-testid="bulk-confirm-send"
          :loading="checking || submitting"
          :disabled="!confirmation || !canManageDelivery"
          @click="confirmDelivery"
        >
          {{ $t('bulkLeadHandoff.confirm') }}
        </el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="showTemplateDialog"
      :title="editedTemplateId ? deliveryText('editTemplate') : deliveryText('createTemplate')"
      :close-on-click-modal="!savingTemplate"
      :close-on-press-escape="!savingTemplate"
      :show-close="!savingTemplate"
      destroy-on-close
      width="60%"
    >
      <el-form
        ref="templateFormRef"
        :model="templateForm"
        :rules="templateRules"
        :disabled="savingTemplate"
        label-width="100px"
        @submit.prevent
      >
        <el-form-item
          :label="$t('名称')"
          prop="name"
        >
          <el-input
            v-model="templateForm.name"
            :placeholder="$t('请输入模板名称')"
            maxlength="255"
          />
        </el-form-item>
        <el-form-item
          :label="deliveryText('content')"
          prop="content"
        >
          <el-input
            v-model="templateForm.content"
            type="textarea"
            :rows="6"
            :placeholder="$t('请输入消息内容')"
            maxlength="4096"
            show-word-limit
          />
          <div class="template-help">
            <strong>{{ deliveryText('variables') }}</strong>
            <code v-pre>{{.name}} {{.phone}} {{.company}} {{.source}}</code>
          </div>
        </el-form-item>
        <el-form-item
          :label="$t('分类')"
          prop="category"
        >
          <el-select
            v-model="templateForm.category"
            :placeholder="$t('请选择分类')"
          >
            <el-option
              v-for="(label, category) in templateCategories"
              :key="category"
              :label="label"
              :value="category"
            />
          </el-select>
        </el-form-item>
        <el-form-item
          :label="$t('状态')"
          prop="is_active"
        >
          <el-switch
            v-model="templateForm.is_active"
            :active-text="$t('启用')"
            :inactive-text="$t('禁用')"
          />
        </el-form-item>
        <el-form-item :label="$t('描述')">
          <el-input
            v-model="templateForm.description"
            :placeholder="$t('请输入模板描述')"
            type="textarea"
            :rows="3"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <span class="dialog-footer">
          <el-button
            :disabled="savingTemplate"
            @click="showTemplateDialog = false"
          >{{ $t('取消') }}</el-button>
          <el-button
            type="primary"
            :loading="savingTemplate"
            @click="saveTemplate"
          >{{ $t('确定') }}</el-button>
        </span>
      </template>
    </el-dialog>
    <el-dialog
      :model-value="!!selectedRecord"
      :title="deliveryText('history')"
      width="min(640px, 95vw)"
      @close="selectedRecord = null"
    >
      <el-alert
        v-if="selectedRecord?.status === 'uncertain'"
        :title="deliveryText('checkReceipt')"
        type="warning"
        :closable="false"
        show-icon
      />
      <el-descriptions
        v-if="selectedRecord"
        :column="2"
        border
      >
        <el-descriptions-item
          :label="deliveryText('queueId')"
          :span="2"
        >
          {{ selectedRecord.queue_id }}
        </el-descriptions-item>
        <el-descriptions-item :label="$t('状态')">
          {{ getStatusText(selectedRecord.status) }}
        </el-descriptions-item>
        <el-descriptions-item :label="deliveryText('total')">
          {{ selectedRecord.totalCount }}
        </el-descriptions-item>
        <el-descriptions-item :label="$t('已发送条数')">
          {{ selectedRecord.sentCount }}
        </el-descriptions-item>
        <el-descriptions-item :label="$t('失败')">
          {{ selectedRecord.failedCount }}
        </el-descriptions-item>
        <el-descriptions-item :label="$t('reachPipeline.createdAt')">
          {{ fmtTime(selectedRecord.createdAt) }}
        </el-descriptions-item>
        <el-descriptions-item :label="$t('更新时间')">
          {{ fmtTime(selectedRecord.updatedAt) }}
        </el-descriptions-item>
      </el-descriptions>
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, inject, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { routeLocationKey } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import DOMPurify from 'dompurify'
import { useUserStore } from '@/stores/user'
import { usePermissionStore } from '@/stores/permission'
import { confirmedLeadPhone, fetchBulkLeads, leadSelectionScope, takeLeadSelection } from '@/utils/bulkLeadSelection'
import { createTemplate, deleteTemplate as removeTemplate, getSendRecords, getTemplates, listConfirmedSenders, sendConfirmedMessages, updateTemplate } from '@/api/bulkMessaging'
import { clueApi } from '@/api/clue'
import { isUserReportedError } from '@/utils/errorReporting'
import { toList } from '@/utils/list'
import { fmtTime } from '@/utils/time'

const { t: translate } = useI18n({ useScope: 'global' })
const { t: deliveryText } = useI18n({
  useScope: 'local',
  messages: {
    zh: {
      sendingUnavailable: () => '当前服务暂不支持精确发送或无法读取发送账号。仍可核对联系人、预览模板和查阅记录。',
      noSender: () => '没有可用的 WhatsApp Cloud 发送账号，请检查账号配置。',
      duplicate: () => '所选联系人包含重复号码，请移除重复项。',
      tooMany: () => '每次最多选择 1000 名联系人。',
      invalidTemplate: () => '请使用 {{.name}} 等带点的模板变量。当前模板仅供示例预览，无法发送。',
      invalidText: () => '请检查每位收件人的正文，替换变量后内容不能为空或超过 4096 个字符。',
      sendNow: () => '立即发送',
      changed: () => '发送账号或模板已变化，请重新选择并核对。',
      uncertain: () => '本次提交结果尚未确认，请先查看发送记录，避免重复发送。',
      missingReceipt: () => '发送结果待核实',
      checkReceipt: () => '部分消息未收到明确回执，请先到 WhatsApp 核实，避免重复发送。',
      accepted: () => '已加入发送队列，请在发送记录中查看结果。',
      preview: () => '消息预览',
      example: () => '示例预览',
      filterLeads: () => '按姓名或号码筛选',
      loadedLeads: () => '已加载线索',
      selected: () => '已选联系人',
      remove: () => '移除',
      createTemplate: () => '新建模板',
      editTemplate: () => '编辑模板',
      content: () => '模板内容',
      variables: () => '模板变量',
      marketing: () => '营销推广',
      customer_service: () => '客户服务',
      notification: () => '活动通知',
      product: () => '产品介绍',
      history: () => '发送记录',
      queueId: () => '队列 ID',
      total: () => '总数',
      timeout: () => '已超时',
      missingPhone: () => '无可用手机号'
    },
    en: {
      sendingUnavailable: () => 'Confirmed delivery is unavailable or sending accounts could not be loaded. You can still review contacts, templates and history.',
      noSender: () => 'No WhatsApp Cloud sender is available. Check your account settings.',
      duplicate: () => 'Remove duplicate phone numbers from the selection.',
      tooMany: () => 'Select up to 1,000 contacts at a time.',
      invalidTemplate: () => 'Use dotted variables such as {{.name}}. This template is available for sample preview only.',
      invalidText: () => 'Check each message. After replacing variables it must contain 1 to 4,096 characters.',
      sendNow: () => 'Send now',
      changed: () => 'The sender or template changed. Select and review again.',
      uncertain: () => 'Submission could not be confirmed. Check sending history before sending again.',
      missingReceipt: () => 'Unconfirmed outcome',
      checkReceipt: () => 'Some messages have no definitive receipt. Check WhatsApp first to avoid duplicate messages.',
      accepted: () => 'Queued for sending. Check sending history for results.',
      preview: () => 'Message preview',
      example: () => 'Sample preview',
      filterLeads: () => 'Filter by name or number',
      loadedLeads: () => 'Loaded leads',
      selected: () => 'Selected contacts',
      remove: () => 'Remove',
      createTemplate: () => 'New template',
      editTemplate: () => 'Edit template',
      content: () => 'Template content',
      variables: () => 'Template variables',
      marketing: () => 'Marketing',
      customer_service: () => 'Customer service',
      notification: () => 'Event notification',
      product: () => 'Product overview',
      history: () => 'Sending history',
      queueId: () => 'Queue ID',
      total: () => 'Total',
      timeout: () => 'Timed out',
      missingPhone: () => 'No valid phone number'
    }
  }
})

const route = inject(routeLocationKey, null)
const userStore = route ? useUserStore() : null
const permission = route ? usePermissionStore() : null
const canReadHistory = computed(() => !!permission?.hasMenuKey('whatsappGroupMessaging'))
const activeTab = ref('send')
const deliveryScope = computed(() => leadSelectionScope(userStore?.userInfo))
const canManageDelivery = computed(() => !!userStore?.isAdmin && !!deliveryScope.value)
const senders = ref([])
const senderId = ref('')
const senderLoading = ref(false)
const deliveryError = ref('')
const confirmation = ref(null)
const checking = ref(false)
const submitting = ref(false)
const previewTemplateId = ref('')
const selectedLeadIds = ref([])
const allLeads = ref([])
const leadLoading = ref(false)
const templates = ref([])
const templateLoading = ref(false)
const templatePagination = reactive({ currentPage: 1, pageSize: 20 })
const showTemplateDialog = ref(false)
const editedTemplateId = ref('')
const savingTemplate = ref(false)
const templateFormRef = ref()
const templateForm = ref(templateFields())
const sendRecords = ref([])
const selectedRecord = ref(null)
const recordLoading = ref(false)
const recordPagination = reactive({ currentPage: 1, pageSize: 20, total: 0 })
let leadRequest = 0
let templateRequest = 0
let recordRequest = 0
let identityVersion = 0
let senderRequest = 0
let reviewVersion = 0

const transferData = computed(() => allLeads.value.map(lead => ({
  key: lead.id,
  label: `${lead.name} (${lead.phone || deliveryText('missingPhone')})`,
  disabled: !lead.phone
})))
const selectedRecipients = computed(() => {
  const byId = new Map(allLeads.value.map(lead => [lead.id, lead]))
  return selectedLeadIds.value.map(id => byId.get(id)).filter(lead => lead?.phone)
})

function selectRecipients(ids) {
  if (ids.some(id => !allLeads.value.some(lead => lead.id === id && lead.phone))) {
    ElMessage.warning(translate('bulkLeadHandoff.unavailable'))
    return
  }
  selectedLeadIds.value = ids
}

async function listLeadAccounts(page, limit) {
  const response = await clueApi.list(page, limit)
  const rows = Array.isArray(response) ? response : response?.list
  if (!Array.isArray(rows)) throw new Error('Invalid lead list')
  return {
    total: response.total ?? rows.length,
    list: rows.map(lead => ({
      id: lead.id ?? lead.ID, name: lead.name ?? lead.Name, address: lead.address ?? lead.Address ?? '',
      account: confirmedLeadPhone(lead)
    }))
  }
}

async function loadLeads(selectedIds = []) {
  const request = ++leadRequest
  leadLoading.value = true
  try {
    let firstPage
    const list = (page, limit) => page === 1 ? (firstPage ??= listLeadAccounts(page, limit)) : listLeadAccounts(page, limit)
    let leads
    try {
      leads = await fetchBulkLeads(list, selectedIds)
    } catch (error) {
      if (!selectedIds.length || error?.message !== 'Selected leads unavailable') throw error
      leads = await fetchBulkLeads(list)
      selectedIds = []
      if (request === leadRequest) ElMessage.warning(translate('bulkLeadHandoff.unavailable'))
    }
    if (request !== leadRequest) return
    allLeads.value = leads
    selectedLeadIds.value = selectedIds
  } catch (error) {
    if (request !== leadRequest) return
    allLeads.value = []
    selectedLeadIds.value = []
    if (!isUserReportedError(error)) ElMessage.error(translate(selectedIds.length ? 'bulkLeadHandoff.unavailable' : '加载线索失败'))
  } finally {
    if (request === leadRequest) leadLoading.value = false
  }
}

function resetForm() {
  cancelConfirmation()
  leadRequest++
  leadLoading.value = false
  senderId.value = ''
  previewTemplateId.value = ''
  selectedLeadIds.value = []
}

const activeTemplates = computed(() => templates.value.filter(template => template.id && template.is_active))
const selectedTemplate = computed(() => activeTemplates.value.find(item => item.id === previewTemplateId.value))
const selectedSender = computed(() => senders.value.find(item => item.id === senderId.value))
const templateVariable = /{{[ \t\r\n]*\.(name|phone|email|company|source)[ \t\r\n]*}}/g
const deliveryNotice = computed(() => {
  if (!canManageDelivery.value) return ''
  if (deliveryError.value) return deliveryText(deliveryError.value)
  if (!senderLoading.value && !senders.value.length) return deliveryText('noSender')
  if (selectedLeadIds.value.length > 1000) return deliveryText('tooMany')
  const numbers = selectedRecipients.value.map(lead => lead.phone.replace(/^\+/, ''))
  if (new Set(numbers).size !== numbers.length) return deliveryText('duplicate')
  const content = selectedTemplate.value?.content || ''
  if (selectedTemplate.value && (!content.trim() || /{{|}}/.test(content.replace(templateVariable, '')))) return deliveryText('invalidTemplate')
  if (content && ([...content].length > 4096 || selectedRecipients.value.some(recipient => {
    const text = renderText(content, recipient)
    return !text.trim() || [...text].length > 4096
  }))) return deliveryText('invalidText')
  return ''
})
const canSend = computed(() => canManageDelivery.value && !deliveryNotice.value && !!selectedSender.value && !!selectedTemplate.value &&
  !checking.value && !submitting.value && !leadLoading.value && !senderLoading.value && !templateLoading.value &&
  selectedLeadIds.value.length > 0 && selectedRecipients.value.length === selectedLeadIds.value.length)
const pageTemplates = computed(() => {
  const start = (templatePagination.currentPage - 1) * templatePagination.pageSize
  return templates.value.slice(start, start + templatePagination.pageSize)
})
const templateCategories = computed(() => ({
  marketing: deliveryText('marketing'), customer_service: deliveryText('customer_service'), notification: deliveryText('notification'), product: deliveryText('product')
}))
const templateRules = computed(() => ({
  name: [{ required: true, whitespace: true, message: translate('请输入模板名称'), trigger: 'blur' }],
  content: [{ required: true, whitespace: true, message: translate('请输入消息内容'), trigger: 'blur' }]
}))
const renderedContent = computed(() => {
  const template = selectedTemplate.value
  if (!template?.content) return ''
  const sample = { name: '张三', phone: '13800138000', company: '示例公司' }
  const preview = renderText(template.content.replace(/{{(name|phone|email|company|source)}}/g, '{{.$1}}'), sample)
  return DOMPurify.sanitize(preview, { USE_PROFILES: { html: true } })
})

function renderText(content, recipient) {
  const variables = { name: recipient.name, phone: recipient.phone, company: recipient.company, email: '', source: 'whatsapp' }
  return content.replace(templateVariable, (_, key) => variables[key])
}

function senderOptions(response) {
  return toList(response).filter(sender => sender.id && sender.phone_id).map(({ id, name, phone_id }) => ({ id, name, phone_id }))
}

async function loadSenders() {
  if (!canManageDelivery.value) return
  const request = ++senderRequest
  senderLoading.value = true
  try {
    const response = await listConfirmedSenders()
    if (request !== senderRequest) return
    senders.value = senderOptions(response)
    deliveryError.value = ''
  } catch {
    if (request !== senderRequest) return
    senders.value = []
    deliveryError.value = 'sendingUnavailable'
  } finally {
    if (request === senderRequest) senderLoading.value = false
  }
}

function cancelConfirmation() {
  if (submitting.value) return
  reviewVersion++
  checking.value = false
  confirmation.value = null
}

function deliverySnapshot(sender, template, recipients, confirmationId) {
  return {
    confirmation_id: confirmationId,
    tenant_id: String(userStore.userInfo.tenant_id),
    user_id: String(userStore.userInfo.id),
    account_id: sender.id,
    sender_name: sender.name,
    sender_phone_id: sender.phone_id,
    template_id: template.id,
    template_name: template.name,
    template_content: template.content,
    recipients: recipients.map(({ id, name, phone, company }) => ({ lead_id: id, name, phone, company }))
  }
}

async function reviewDelivery() {
  if (!canSend.value || confirmation.value) return
  const snapshot = deliverySnapshot(selectedSender.value, selectedTemplate.value, selectedRecipients.value)
  await verifyDelivery(snapshot, false)
}

async function confirmDelivery() {
  if (!canSend.value || !confirmation.value) return
  await verifyDelivery(confirmation.value, true)
}

async function verifyDelivery(snapshot, confirmed) {
  const review = ++reviewVersion
  const identity = identityVersion
  const ids = snapshot.recipients.map(recipient => recipient.lead_id)
  const stillCurrent = () => identity === identityVersion && review === reviewVersion && canManageDelivery.value &&
    senderId.value === snapshot.account_id && previewTemplateId.value === snapshot.template_id &&
    selectedLeadIds.value.length === ids.length && ids.every((id, index) => selectedLeadIds.value[index] === id)
  checking.value = true
  try {
    const [leads, accountResponse, templateResponse] = await Promise.all([
      fetchBulkLeads(listLeadAccounts, ids), listConfirmedSenders(), getTemplates()
    ])
    if (!stillCurrent()) return
    allLeads.value = leads
    senders.value = senderOptions(accountResponse)
    templates.value = templateOptions(templateResponse)
    const sender = selectedSender.value
    const template = selectedTemplate.value
    if (!sender || sender.name !== snapshot.sender_name || sender.phone_id !== snapshot.sender_phone_id ||
      !template || template.name !== snapshot.template_name || template.content !== snapshot.template_content) {
      resetForm()
      ElMessage.warning(deliveryText('changed'))
      return
    }
    if (deliveryNotice.value || selectedRecipients.value.length !== ids.length) {
      cancelConfirmation()
      return
    }
    const current = deliverySnapshot(sender, template, selectedRecipients.value, snapshot.confirmation_id)
    if (!confirmed || JSON.stringify(current) !== JSON.stringify(snapshot)) {
      current.confirmation_id = crypto.randomUUID()
      confirmation.value = current
      if (confirmed) ElMessage.warning(translate('bulkLeadHandoff.changed'))
      return
    }
    submitting.value = true
    const result = await sendConfirmedMessages(current)
    if (identity !== identityVersion || review !== reviewVersion) return
    if (typeof result?.queue_id !== 'string' || !result.queue_id.trim() || result.count !== ids.length) {
      deliveryError.value = 'uncertain'
    } else {
      ElMessage.success(`${deliveryText('accepted')} ${result.queue_id}`)
    }
    recordPagination.currentPage = 1
    loadSendRecords()
  } catch (error) {
    if (identity !== identityVersion || review !== reviewVersion) return
    if (submitting.value) {
      const status = error?.response?.status
      if (status === 404 || status === 405) {
        deliveryError.value = 'sendingUnavailable'
        senders.value = []
      } else if (![400, 401, 403, 409].includes(status)) {
        deliveryError.value = 'uncertain'
        loadSendRecords()
      } else if (!isUserReportedError(error)) ElMessage.error(translate('发送失败'))
    } else {
      allLeads.value = []
      resetForm()
      if (!isUserReportedError(error)) ElMessage.error(translate('bulkLeadHandoff.unavailable'))
    }
  } finally {
    if (identity === identityVersion && review === reviewVersion) {
      checking.value = false
      if (submitting.value) {
        submitting.value = false
        resetForm()
      }
    }
  }
}

function templateOptions(response) {
  return toList(response).map(template => ({
    ...template,
    is_active: (template.is_active ?? template.isActive) === true,
    updated_at: template.updated_at ?? template.updatedAt
  }))
}

function handleTemplateSizeChange(size) {
  templatePagination.pageSize = size
  templatePagination.currentPage = 1
}

async function loadTemplates() {
  const request = ++templateRequest
  templateLoading.value = true
  try {
    const response = await getTemplates()
    if (request !== templateRequest) return
    templates.value = templateOptions(response)
    const lastPage = Math.max(1, Math.ceil(templates.value.length / templatePagination.pageSize))
    templatePagination.currentPage = Math.min(templatePagination.currentPage, lastPage)
    if (!activeTemplates.value.some(item => item.id === previewTemplateId.value)) previewTemplateId.value = ''
  } catch (error) {
    if (request !== templateRequest) return
    templates.value = []
    previewTemplateId.value = ''
    if (!isUserReportedError(error)) ElMessage.error(translate('加载模板失败'))
  } finally {
    if (request === templateRequest) templateLoading.value = false
  }
}

function templateFields(template = {}) {
  return {
    name: template.name ?? '',
    content: template.content ?? '',
    category: template.category ?? 'marketing',
    is_active: template.is_active ?? true,
    description: template.description ?? ''
  }
}

function openTemplate(template) {
  if (!userStore?.isAdmin || savingTemplate.value || (template && !template.id)) return
  editedTemplateId.value = template?.id || ''
  templateForm.value = templateFields(template)
  templateFormRef.value?.clearValidate()
  showTemplateDialog.value = true
}

async function deleteTemplate(row) {
  if (!userStore?.isAdmin || !row.id) return
  const identity = identityVersion
  try {
    await ElMessageBox.confirm(`${translate('确认删除')} “${row.name}”?`, translate('确认删除'), { type: 'warning' })
    if (identity !== identityVersion || !userStore.isAdmin) return
    await removeTemplate(row.id)
    if (identity !== identityVersion) return
    ElMessage.success(translate('模板删除成功'))
    loadTemplates()
  } catch (error) {
    if (identity === identityVersion && !isUserReportedError(error)) ElMessage.error(translate('删除失败'))
  }
}

async function saveTemplate() {
  if (!userStore?.isAdmin || !showTemplateDialog.value || savingTemplate.value) return
  const identity = identityVersion
  const id = editedTemplateId.value
  savingTemplate.value = true
  try {
    const valid = await templateFormRef.value.validate().catch(() => false)
    if (!valid || identity !== identityVersion || !userStore.isAdmin) return
    const payload = templateFields(templateForm.value)
    if (id) await updateTemplate(id, payload)
    else await createTemplate(payload)
    if (identity !== identityVersion) return
    ElMessage.success(translate(id ? '模板更新成功' : '模板创建成功'))
    showTemplateDialog.value = false
    if (!id) templatePagination.currentPage = 1
    loadTemplates()
  } catch (error) {
    if (identity === identityVersion && !isUserReportedError(error)) ElMessage.error(translate('保存失败'))
  } finally {
    if (identity === identityVersion) savingTemplate.value = false
  }
}

function recordStatusType(row) {
  if (row.status === 'failed') return 'danger'
  if (row.status === 'timeout' || row.status === 'uncertain' || row.failedCount > 0) return 'warning'
  return row.status === 'completed' ? 'success' : 'info'
}

function getStatusText(status) {
  switch (status) {
    case 'completed': return translate('已完成')
    case 'timeout': return deliveryText('timeout')
    case 'uncertain': return deliveryText('missingReceipt')
    case 'failed': return translate('失败')
    case 'pending': return translate('待处理')
    default: return status || '-'
  }
}

async function loadSendRecords() {
  if (!canReadHistory.value) return
  const request = ++recordRequest
  recordLoading.value = true
  try {
    const response = await getSendRecords({ page: recordPagination.currentPage, limit: recordPagination.pageSize })
    if (request !== recordRequest) return
    sendRecords.value = toList(response).map(record => ({ ...record, queue_id: record.queue_id ?? record.id }))
    recordPagination.total = response?.total ?? sendRecords.value.length
  } catch (error) {
    if (request !== recordRequest) return
    sendRecords.value = []
    recordPagination.total = 0
    if (!isUserReportedError(error)) ElMessage.error(translate('加载发送记录失败'))
  } finally {
    if (request === recordRequest) recordLoading.value = false
  }
}

function handleRecordSizeChange(size) {
  recordPagination.pageSize = size
  handleRecordCurrentChange(1)
}

function handleRecordCurrentChange(page) {
  recordPagination.currentPage = page
  loadSendRecords()
}

watch([previewTemplateId, senderId, selectedLeadIds], () => {
  if (confirmation.value || checking.value) cancelConfirmation()
}, { deep: true, flush: 'sync' })

watch(() => route?.query.leadSelection, token => {
  const ids = token ? takeLeadSelection(token, userStore?.userInfo) : []
  resetForm()
  if (!ids) ElMessage.warning(translate('bulkLeadHandoff.unavailable'))
  loadLeads(ids || [])
}, { immediate: true })

watch([deliveryScope, canManageDelivery], (_, previousScope) => {
  identityVersion++
  submitting.value = false
  senderRequest++
  senderLoading.value = false
  senders.value = []
  deliveryError.value = ''
  if (previousScope.length) {
    resetForm()
    allLeads.value = []
    loadLeads()
  }
  templates.value = []
  templatePagination.currentPage = 1
  showTemplateDialog.value = false
  savingTemplate.value = false
  editedTemplateId.value = ''
  templateForm.value = templateFields()
  loadSenders()
  loadTemplates()
}, { immediate: true })

watch([deliveryScope, canReadHistory], () => {
  recordRequest++
  recordLoading.value = false
  sendRecords.value = []
  selectedRecord.value = null
  recordPagination.currentPage = 1
  recordPagination.total = 0
  if (!canReadHistory.value && activeTab.value === 'records') activeTab.value = 'send'
  loadSendRecords()
}, { immediate: true })

onBeforeUnmount(() => {
  identityVersion++
  senderRequest++
  leadRequest++
  templateRequest++
  recordRequest++
})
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

.template-help code {
  background-color: #eee;
  padding: 2px 4px;
  border-radius: 3px;
  font-family: monospace;
}

.confirmed-recipients {
  max-height: 45vh;
  overflow: auto;
  overflow-wrap: anywhere;
}

.confirmed-recipients p {
  white-space: pre-wrap;
}
</style>
