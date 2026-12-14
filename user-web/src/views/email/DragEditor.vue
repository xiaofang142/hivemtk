<template>
  <div class="email-editor">
    <el-row :gutter="16">
      <el-col :span="16">
        <el-card>
          <template #header>
            <div class="card-header">
              <span>{{ t('emailEditor.title') }}</span>
              <div class="editor-actions">
                <el-button @click="preview(600)">
                  {{ t('emailEditor.desktop') }}
                </el-button>
                <el-button @click="preview(375)">
                  {{ t('emailEditor.mobile') }}
                </el-button>
                <el-button
                  type="primary"
                  :loading="saving"
                  @click="save"
                >
                  {{ t('common.save') }}
                </el-button>
              </div>
            </div>
          </template>
          <p class="hint">
            {{ t('emailEditor.saveFormat') }}
          </p>
          <div class="block-palette">
            <div
              v-for="block in blockTypes"
              :key="block.type"
              class="block-item"
              role="button"
              tabindex="0"
              :aria-label="t('emailEditor.addBlock', { label: blockLabel(block.type) })"
              draggable="true"
              @dragstart="onDragStart($event, block.type)"
              @click="addBlock(block.type)"
              @keydown.enter.prevent="addBlock(block.type)"
              @keydown.space.prevent="addBlock(block.type)"
            >
              <el-icon><component :is="block.icon" /></el-icon>
              <span>{{ blockLabel(block.type) }}</span>
            </div>
          </div>
          <div
            class="canvas"
            role="presentation"
            @drop.prevent="onDrop"
            @dragover.prevent
          >
            <section
              v-for="(block, index) in blocks"
              :key="block.id"
              class="canvas-block"
              :aria-label="`${index + 1}. ${blockLabel(block.type)}`"
            >
              <div class="block-header">
                <strong>{{ index + 1 }}. {{ blockLabel(block.type) }}</strong>
                <el-button-group size="small">
                  <el-button
                    :disabled="index === 0"
                    :aria-label="t('emailEditor.up')"
                    @click="moveBlock(block.id, -1)"
                  >
                    ↑
                  </el-button>
                  <el-button
                    :disabled="index === blocks.length - 1"
                    :aria-label="t('emailEditor.down')"
                    @click="moveBlock(block.id, 1)"
                  >
                    ↓
                  </el-button>
                  <el-button
                    type="danger"
                    :aria-label="t('emailEditor.remove')"
                    @click="removeBlock(block.id)"
                  >
                    {{ t('emailEditor.remove') }}
                  </el-button>
                </el-button-group>
              </div>
              <el-form
                class="block-fields"
                label-position="top"
                @submit.prevent
              >
                <el-form-item
                  v-for="field in block.fields"
                  :key="field.key"
                  :label="fieldLabel(field.key)"
                >
                  <el-input
                    v-model="block.values[field.key]"
                    :aria-label="fieldLabel(field.key)"
                    :type="field.type || 'text'"
                    :min="field.min"
                    :max="field.max"
                    :step="field.step"
                    :rows="field.type === 'textarea' ? 4 : undefined"
                  />
                </el-form-item>
              </el-form>
            </section>
            <div
              v-if="blocks.length === 0"
              class="empty"
            >
              {{ t('emailEditor.empty') }}
            </div>
          </div>
        </el-card>
      </el-col>
      <el-col :span="8">
        <el-card>
          <template #header>
            <span>{{ t('emailEditor.settings') }}</span>
          </template>
          <el-form
            label-position="top"
            @submit.prevent
          >
            <el-form-item :label="t('emailEditor.subject')">
              <el-input
                v-model="subject"
                :aria-label="t('emailEditor.subject')"
              />
            </el-form-item>
            <el-form-item :label="t('emailEditor.recipients')">
              <el-input
                v-model="pendingEmail"
                :aria-label="t('emailEditor.recipients')"
                :disabled="testDisabled"
                maxlength="320"
                inputmode="email"
                @keyup.enter="addRecipient"
              >
                <template #append>
                  <el-button
                    :disabled="testDisabled"
                    @click="addRecipient"
                  >
                    {{ t('emailEditor.addRecipient') }}
                  </el-button>
                </template>
              </el-input>
              <div class="test-recipients">
                <el-tag
                  v-for="(email, index) in recipients"
                  :key="email"
                  :closable="!testDisabled"
                  @close="recipients.splice(index, 1)"
                >
                  {{ email }}
                </el-tag>
              </div>
              <span class="hint">{{ user.isAdmin ? t('emailEditor.recipientHint') : t('emailEditor.adminOnly') }}</span>
              <p
                v-if="testHold"
                role="alert"
              >
                {{ t(testHold) }}
              </p>
            </el-form-item>
            <el-form-item>
              <el-button
                :loading="sending"
                :disabled="testDisabled"
                @click="sendTest"
              >
                {{ t('emailEditor.send') }}
              </el-button>
            </el-form-item>
          </el-form>
          <el-divider />
          <h4>{{ t('emailEditor.variables') }}</h4>
          <p class="hint">
            {{ t('emailEditor.variableHint') }}
          </p>
          <el-tag
            v-for="variable in builtinVars"
            :key="variable"
            size="small"
            style="margin: 2px"
          >
            {{ variable }}
          </el-tag>
        </el-card>
      </el-col>
    </el-row>

    <el-dialog
      v-model="previewVisible"
      :title="previewWidth === 375 ? t('emailEditor.mobile') : t('emailEditor.desktop')"
      width="min(688px, 96vw)"
      destroy-on-close
    >
      <div class="preview-viewport">
        <iframe
          class="preview-frame"
          :style="{ width: `${previewWidth}px` }"
          :srcdoc="previewHtml"
          sandbox=""
          referrerpolicy="no-referrer"
          :title="t('emailEditor.preview')"
        />
      </div>
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage } from 'element-plus'
import { useUserStore } from '@/stores/user'
import { emailApi } from '@/api/email'
import { sendEditorTest } from '@/api/emailEditor'
import { isUserReportedError } from '@/utils/errorReporting'
import { blockTypes, compileEmail, createBlock } from './editorBlocks'
import { subjectTooLong } from './draftContent'

const { t } = useI18n()
const user = useUserStore()
const blockLabel = type => t('emailEditor.blocks.' + type)
const fieldLabel = key => t('emailEditor.fields.' + key)
const builtinVars = [
  '{{customer.name}}', '{{order.id}}', '{{order.amount}}',
  '{{product.title}}', '{{agent.name}}', '{{coupon.code}}'
]
const blocks = ref([])
let nextBlockId = 1
const subject = ref('')
const recipients = ref([])
const pendingEmail = ref('')
const sending = ref(false)
const testHold = ref('')
const testDisabled = computed(() => sending.value || !user.isAdmin || Boolean(testHold.value))
const previewVisible = ref(false)
const previewWidth = ref(600)
const previewHtml = ref('')
const saving = ref(false)
let savedDraft = null

function onDragStart(event, type) {
  event.dataTransfer.setData('blockType', type)
  event.dataTransfer.effectAllowed = 'copy'
}

function onDrop(event) {
  addBlock(event.dataTransfer?.getData('blockType'))
}

function addBlock(type) {
  const block = createBlock(type, nextBlockId++, t)
  if (block) blocks.value.push(block)
}

function moveBlock(id, offset) {
  const index = blocks.value.findIndex(block => block.id === id)
  const target = index + offset
  if (index < 0 || target < 0 || target >= blocks.value.length) return
  const [block] = blocks.value.splice(index, 1)
  blocks.value.splice(target, 0, block)
}

function removeBlock(id) {
  blocks.value = blocks.value.filter(block => block.id !== id)
}

function currentHtml() {
  try {
    return compileEmail(blocks.value, t)
  } catch (error) {
    previewVisible.value = false
    previewHtml.value = ''
    ElMessage.error(error.message)
    return null
  }
}

function preview(width) {
  const html = currentHtml()
  if (!html) return
  previewWidth.value = width
  previewHtml.value = html
  previewVisible.value = true
}

async function save() {
  if (saving.value) return
  const content = currentHtml()
  if (!content) return
  const title = subject.value.trim() || t('emailEditor.unnamed')
  if (subjectTooLong(title)) return ElMessage.warning(t('emailEditor.subjectTooLong'))
  const draft = { subject: title, content }
  if (savedDraft?.content === content && savedDraft.subject === draft.subject) {
    ElMessage.info(t('emailEditor.unchanged'))
    return
  }
  saving.value = true
  try {
    let id = savedDraft?.id
    if (id) {
      await emailApi.updateDraft(id, draft)
    } else {
      const created = await emailApi.createDraft(draft)
      id = created?.id
      if (!/^[\da-f]{8}-(?:[\da-f]{4}-){3}[\da-f]{12}$/i.test(id)) {
        ElMessage.error(t('emailEditor.saveFailed'))
        return
      }
    }
    savedDraft = { id, ...draft }
    ElMessage.success(t('emailEditor.saved'))
  } catch (error) {
    if (!isUserReportedError(error)) ElMessage.error(t('emailEditor.saveFailed'))
  } finally {
    saving.value = false
  }
}

function addRecipient() {
  if (testDisabled.value) return false
  const email = pendingEmail.value.trim()
  if (email.length > 320) {
    ElMessage.warning(t('emailEditor.emailTooLong'))
    return false
  }
  const valid = /^[a-z\d_%+-]+(?:\.[a-z\d_%+-]+)*@(?:[a-z\d](?:[a-z\d-]*[a-z\d])?\.)+[a-z]{2,}$/i
  if (!valid.test(email) || /[\r\n]/.test(pendingEmail.value)) {
    ElMessage.warning(t('emailEditor.invalidEmail'))
    return false
  }
  if (recipients.value.some(address => address.toLowerCase() === email.toLowerCase())) {
    pendingEmail.value = ''
    ElMessage.warning(t('emailEditor.duplicate'))
    return false
  }
  if (recipients.value.length >= 5) {
    ElMessage.warning(t('emailEditor.tooMany'))
    return false
  }
  recipients.value.push(email)
  pendingEmail.value = ''
  return true
}

function reportTestResult(result, expected) {
  const { sent, failed } = result ?? {}
  if (!Number.isInteger(sent) || !Number.isInteger(failed) || sent < 0 || failed < 0 || sent + failed !== expected) {
    testHold.value = 'emailEditor.unknown'
  } else if (!sent) {
    testHold.value = 'emailEditor.unknown'
    ElMessage.error(t('emailEditor.failed'))
  } else if (failed) {
    testHold.value = 'emailEditor.partialHold'
    ElMessage.warning(t('emailEditor.partial', { sent, failed }))
  } else {
    ElMessage.success(t('emailEditor.sent', { count: sent }))
  }
}

async function sendTest() {
  if (testDisabled.value) return
  const title = subject.value.trim()
  if (!title) return ElMessage.warning(t('emailEditor.subjectRequired'))
  if (subjectTooLong(title)) return ElMessage.warning(t('emailEditor.subjectTooLong'))
  if (pendingEmail.value.trim() && !addRecipient()) return
  if (!recipients.value.length) return ElMessage.warning(t('emailEditor.invalidEmail'))
  const html = currentHtml()
  if (!html) return
  const to = [...recipients.value]
  sending.value = true
  try {
    const result = await sendEditorTest({ subject: title, html, to })
    reportTestResult(result, to.length)
  } catch (error) {
    if (![400, 401, 403, 429].includes(error?.status)) testHold.value = 'emailEditor.unknown'
    else if (!isUserReportedError(error)) ElMessage.error(t('emailEditor.failed'))
  } finally {
    sending.value = false
  }
}
</script>

<style scoped>
.email-editor { padding: 16px; }
.card-header, .block-header { display: flex; flex-wrap: wrap; gap: 8px; justify-content: space-between; align-items: center; }
.editor-actions, .test-recipients { display: flex; flex-wrap: wrap; gap: 8px; }
.editor-actions .el-button { margin-left: 0; }
.test-recipients { margin-top: 6px; max-width: 100%; }
.test-recipients .el-tag { max-width: 100%; }
.test-recipients :deep(.el-tag__content) { overflow: hidden; text-overflow: ellipsis; }
.hint { color: var(--el-text-color-secondary); font-size: 13px; line-height: 1.5; }
.block-palette {
  display: flex; gap: 8px; flex-wrap: wrap; margin-bottom: 16px;
  padding: 12px; background: #F8FAFC; border-radius: 6px;
}
.block-item {
  display: flex; align-items: center; gap: 4px;
  padding: 6px 12px; background: #fff;
  border: 1px solid #E2E8F0; border-radius: 4px;
  cursor: grab; font-size: 12px;
}
.canvas {
  min-height: 400px; padding: 16px;
  background: #fff; border: 2px dashed #E2E8F0; border-radius: 6px;
}
.canvas-block { margin: 8px 0; padding: 12px; border: 1px solid #E2E8F0; border-radius: 4px; }
.canvas-block:hover { border-color: #6366F1; }
.block-fields { display: grid; gap: 12px; margin-top: 12px; grid-template-columns: repeat(auto-fit, minmax(min(180px, 100%), 1fr)); }
.block-fields .el-form-item { margin-bottom: 0; min-width: 0; }
.empty { text-align: center; color: #94A3B8; padding: 60px 0; }
.preview-viewport { overflow: auto; background: var(--el-fill-color-light); }
.preview-frame { display: block; margin: auto; height: min(600px, 70vh); border: 0; background: #fff; }
</style>
