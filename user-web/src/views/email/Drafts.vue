<template>
  <div class="email-drafts">
    <div class="drafts-header">
      <h1>{{ $t('邮件草稿箱') }}</h1>
      <div>
        <el-button @click="$router.push('/email/drag-editor')">
          <el-icon-edit /> {{ $t('拖拽编辑器') }}
        </el-button>
        <el-button
          type="primary"
          @click="handleCreateDraft"
        >
          <el-icon-plus /> {{ $t('新建草稿') }}
        </el-button>
      </div>
    </div>
    
    <el-table
      v-if="filteredDrafts.length > 0"
      :data="filteredDrafts"
      style="width: 100%"
      border
      stripe
      @row-dblclick="openDraft($event.id, 'edit')"
    >
      <el-table-column
        type="selection"
        width="55"
      />
      <el-table-column
        prop="subject"
        :label="$t('主题')"
        min-width="200"
      />
      <el-table-column
        :label="$t('操作')"
        width="300"
        fixed="right"
      >
        <template #default="scope">
          <el-button
            size="small"
            :loading="pendingDetail?.action === 'edit' && pendingDetail.id === scope.row.id"
            @click="openDraft(scope.row.id, 'edit')"
            @dblclick.stop
          >
            {{ $t('编辑') }}
          </el-button>
          <el-button
            size="small"
            type="danger"
            @click="handleDeleteDraft(scope.row.id)"
            @dblclick.stop
          >
            {{ $t('删除') }}
          </el-button>
          <el-button
            size="small"
            type="primary"
            :loading="pendingDetail?.action === 'send' && pendingDetail.id === scope.row.id"
            :disabled="!user.isAdmin || sendNotices.has(scope.row.id)"
            :title="!user.isAdmin ? $t('emailEditor.draftAdminOnly') : undefined"
            @click="openDraft(scope.row.id, 'send')"
            @dblclick.stop
          >
            {{ $t('发送') }}
          </el-button>
          <p v-if="sendNotices.has(scope.row.id)">
            {{ $t(sendNotices.get(scope.row.id)) }}
          </p>
        </template>
      </el-table-column>
    </el-table>

    <div
      v-else
      class="empty-drafts"
    >
      <el-empty description="暂无草稿数据" />
    </div>

    
    <el-dialog 
      v-model="dialogVisible"
      :title="dialogType === 'create' ? '新建草稿' : '编辑草稿'"
      width="70%"
      :before-close="handleClose"
      destroy-on-close
      @open="draftFormRef?.clearValidate()"
    >
      <p>
        支持自定义变量有 {name} {city} {address} {account} 
      </p>
      
      <el-form
        ref="draftFormRef"
        :model="draftForm"
        :rules="formRules"
        :disabled="submitting"
        label-width="80px"
        @submit.prevent
      >
        <el-form-item
          label="主题"
          prop="subject"
        >
          <el-input
            v-model="draftForm.subject"
            placeholder="请输入邮件主题"
          />
        </el-form-item>

        
        <el-form-item
          label="内容"
          prop="content"
        >
          <SimpleEditor
            v-model="draftForm.content"
            :disabled="submitting"
          />
        </el-form-item>
        <el-form-item
          v-if="draftForm.attachments.length"
          :label="$t('emailEditor.attachments')"
        >
          {{ draftForm.attachments.join(', ') }}
        </el-form-item>
        <el-form-item>
          <el-button
            class="draft-preview-toggle"
            native-type="button"
            :aria-pressed="previewVisible"
            @click="previewVisible = !previewVisible"
          >
            {{ $t('emailEditor.preview') }}
          </el-button>
          <iframe
            v-if="previewVisible"
            class="draft-preview"
            sandbox=""
            referrerpolicy="no-referrer"
            :title="$t('emailEditor.preview')"
            :srcdoc="draftContent"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <span class="dialog-footer">
          <el-button
            :disabled="submitting"
            @click="dialogVisible = false"
          >取消</el-button>
          <el-button
            type="primary"
            :loading="submitting"
            @click="submitDraft"
          >保存草稿</el-button>
        </span>
      </template>
    </el-dialog>

    <el-dialog
      v-model="sendDialogVisible"
      title="发送草稿"
      width="560px"
      :before-close="handleClose"
      destroy-on-close
      @open="sendFormRef?.clearValidate()"
    >
      <p
        v-if="sendNotices.has(sendForm.id)"
        role="alert"
      >
        {{ $t(sendNotices.get(sendForm.id)) }}
      </p>
      <el-form
        ref="sendFormRef"
        :model="sendForm"
        :rules="sendRules"
        :disabled="submitting || sendBlocked"
        label-width="90px"
        @submit.prevent
      >
        <el-form-item label="主题">
          <el-input
            :model-value="sendForm.subject"
            disabled
          />
        </el-form-item>
        <el-form-item
          v-if="sendForm.attachments.length"
          :label="$t('发送附件')"
        >
          {{ sendForm.attachments.join(', ') }}
        </el-form-item>
        <el-form-item
          label="收件人"
          prop="to"
        >
          <el-input
            v-model="sendForm.to"
            :placeholder="$t('emailEditor.singleRecipient')"
            inputmode="email"
          />
        </el-form-item>
        <el-form-item
          label="发件账号"
          prop="smtpId"
        >
          <el-select
            v-model="sendForm.smtpId"
            placeholder="请选择邮件代理"
            style="width: 100%"
          >
            <el-option
              v-for="item in smtpList"
              :key="item.id"
              :label="item.name ? `${item.name} (${item.username})` : (item.username || item.server || item.id)"
              :value="String(item.id)"
            />
          </el-select>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button
          :disabled="submitting"
          @click="sendDialogVisible = false"
        >
          取消
        </el-button>
        <el-button
          type="primary"
          :loading="submitting"
          :disabled="sendBlocked"
          @click="submitSend"
        >
          发送
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import i18n from '@/i18n'

import { ref, reactive, computed, shallowRef, onMounted, onBeforeUnmount } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { emailApi } from '@/api/email'
import { useUserStore } from '@/stores/user'
import SimpleEditor from '@/components/SimpleEditor/index.vue'
import { composeDraftContent, subjectTooLong } from './draftContent'

const user = useUserStore()
const drafts = ref([]);
const dialogVisible = ref(false);
const dialogType = ref('create');
const pendingDetail = shallowRef(null);
const submitting = ref(false);
const draftFormRef = ref(null);
const originalContent = ref('')
const previewVisible = ref(false)

const draftForm = reactive({
  id: '',
  subject: '',
  content: '',
  attachments: []
});
const draftContent = computed(() => composeDraftContent(originalContent.value, draftForm.content))

const sendDialogVisible = ref(false);
const sendFormRef = ref(null);
const smtpList = ref([]);
const sendForm = reactive({
  id: '',
  subject: '',
  content: '',
  attachments: [],
  to: '',
  smtpId: ''
});

const sendNotices = reactive(new Map())
const sendBlocked = computed(() => !user.isAdmin || sendNotices.has(sendForm.id))

function validRecipient(value) {
  const address = value.trim()
  if (/[\r\n]/.test(value) || address.length > 254 || address.indexOf('@') > 64) return false
  return /^[a-z\d_%+-]+(?:\.[a-z\d_%+-]+)*@(?:[a-z\d](?:[a-z\d-]{0,61}[a-z\d])?\.)+[a-z]{2,63}$/i.test(address)
}

const sendRules = {
  to: [{ required: true, validator: (_rule, value) => validRecipient(value), message: i18n.global.t('emailEditor.singleRecipient'), trigger: 'blur' }],
  smtpId: [{ required: true, message: '请选择发件账号', trigger: 'change' }]
};


const formRules = {
  subject: [
    { required: true, whitespace: true, message: i18n.global.t('请输入邮件主题'), trigger: 'blur' },
    { validator: (_rule, value) => !subjectTooLong(value), message: i18n.global.t('emailEditor.subjectTooLong'), trigger: 'blur' }
  ],
  content: [
    { required: true, message: i18n.global.t('请输入邮件内容'), trigger: 'blur' }
  ]
};

const filteredDrafts = computed(() => {
  return drafts.value
});

const handleClose = (done) => {
  if (!submitting.value) done()
}

const fetchDrafts = async () => {
  try {
    const response = await emailApi.getDrafts()
    drafts.value = response.list || [];
  } catch (error) {
    console.error('获取草稿列表失败:', error)
    ElMessage.error(i18n.global.t('获取草稿列表失败'))
  }
};


const handleCreateDraft = () => {
  if (submitting.value) return
  pendingDetail.value = null
  dialogType.value = 'create'
  previewVisible.value = false
  originalContent.value = ''
  Object.assign(draftForm, {
    id: '',
    subject: '',
    content: '',
    attachments: []
  });
  dialogVisible.value = true
};

const openDraft = async (id, action) => {
  if (submitting.value || !id) return
  if (action === 'send' && (!user.isAdmin || sendNotices.has(id))) return
  const request = { id, action }
  pendingDetail.value = request
  try {
    const draft = await emailApi.getDraftDetail(id)
    if (pendingDetail.value !== request) return
    if (draft?.id !== id) {
      ElMessage.error(i18n.global.t('获取草稿详情失败'))
      return
    }
    const fields = {
      id,
      subject: draft.subject,
      content: draft.content,
      attachments: draft.attachments || []
    }
    if (action === 'send') {
      Object.assign(sendForm, fields, { to: '', smtpId: '' })
      sendDialogVisible.value = true
      if (!smtpList.value.length) fetchSmtpList()
      return
    }
    previewVisible.value = false
    originalContent.value = fields.content
    Object.assign(draftForm, fields)
    dialogType.value = 'edit'
    dialogVisible.value = true
  } catch (error) {
    if (pendingDetail.value !== request) return
    console.error('获取草稿详情失败:', error)
    ElMessage.error(i18n.global.t('获取草稿详情失败'))
  } finally {
    if (pendingDetail.value === request) pendingDetail.value = null
  }
};

const handleDeleteDraft = (id) => {
  pendingDetail.value = null
  ElMessageBox.confirm(
    '确定要删除此草稿吗？',
    '警告',
    {
      confirmButtonText: '确定',
      cancelButtonText: '取消',
      type: 'warning'
    }
  ).then(async () => {
    try {
      const _response = await emailApi.deleteDraft(id)
      ElMessage.success(i18n.global.t('草稿删除成功'));
      fetchDrafts();
    } catch (error) {
      console.error('删除草稿失败:', error)
      ElMessage.error(i18n.global.t('删除草稿失败'))
    }
  }).catch(() => {})
};

const submitDraft = async () => {
  if (submitting.value || !dialogVisible.value || !draftFormRef.value) return
  submitting.value = true
  try {
    const valid = await draftFormRef.value.validate().catch(() => false)
    if (!valid || !draftFormRef.value) return
    const { id, attachments } = draftForm
    const subject = draftForm.subject.trim()
    const content = draftContent.value
    if (dialogType.value === 'create') {
      await emailApi.createDraft({ id, subject, content })
    } else {
      await emailApi.updateDraft(id, { id, subject, content, attachments })
    }
    ElMessage.success(i18n.global.t(dialogType.value === 'create' ? '草稿创建成功' : '草稿更新成功'))
    dialogVisible.value = false
    fetchDrafts()
  } catch (error) {
    console.error('保存草稿失败:', error)
    ElMessage.error(i18n.global.t('保存草稿失败'))
  } finally {
    submitting.value = false
  }
};

const fetchSmtpList = async () => {
  try {
    const res = await emailApi.getEmailSmtpList()
    smtpList.value = res.list || []
  } catch (error) {
    console.error('获取邮件代理失败:', error)
    ElMessage.error(i18n.global.t('获取邮件代理失败'))
  }
};

const submitSend = async () => {
  if (submitting.value || sendBlocked.value || !sendDialogVisible.value || !sendFormRef.value) return
  const subject = sendForm.subject.trim()
  if (!subject) return ElMessage.error(i18n.global.t('请输入邮件主题'))
  if (subjectTooLong(subject)) return ElMessage.error(i18n.global.t('emailEditor.subjectTooLong'))
  if (!sendForm.content?.trim()) return ElMessage.error(i18n.global.t('请输入邮件内容'))
  const draftId = sendForm.id
  const to = sendForm.to.trim()
  submitting.value = true
  try {
    const valid = await sendFormRef.value.validate().catch(() => false)
    if (!valid || !sendFormRef.value || sendBlocked.value || sendForm.id !== draftId || sendForm.to.trim() !== to) return
    const receipt = await emailApi.sendEmail({
      draftId,
      to,
      subject,
      content: sendForm.content,
      attachments: sendForm.attachments,
      smtpId: sendForm.smtpId,
      immediateSend: true
    })
    if (typeof receipt?.id !== 'string' || !/^[\da-f]{8}-(?:[\da-f]{4}-){3}[\da-f]{12}$/i.test(receipt.id) ||
        receipt.to !== to || receipt.subject !== subject || receipt.status !== 0) {
      sendNotices.set(draftId, 'emailEditor.sendUnknown')
      return
    }
    sendNotices.set(draftId, 'emailEditor.submitted')
    ElMessage.success(i18n.global.t('emailEditor.submitted'))
    sendDialogVisible.value = false
  } catch {
    sendNotices.set(draftId, 'emailEditor.sendUnknown')
  } finally {
    submitting.value = false
  }
}

onBeforeUnmount(() => {
  pendingDetail.value = null
})

onMounted(() => {
  fetchDrafts()
  fetchSmtpList()
});
</script>

<style lang="scss" scoped>
.email-drafts {
  padding: 20px;

  .draft-preview {
    width: 100%;
    height: min(420px, 50vh);
    margin-top: 12px;
    border: 1px solid var(--el-border-color);
  }

  .drafts-header {
    display: flex;
    justify-content: space-between;
    align-items: center;
    margin-bottom: 20px;
  }

  .drafts-search {
    margin-bottom: 20px;
    .el-input {
      width: 400px;
    }
  }

  .empty-drafts {
    padding: 60px 0;
    text-align: center;
  }

  .editor-container {
    border: 1px solid #e5e7eb;
    border-radius: 4px;
    overflow: hidden;
  }
}
</style>

<style>
.email-drafts .el-upload-list__item {
  margin-top: 5px;
}
</style>
