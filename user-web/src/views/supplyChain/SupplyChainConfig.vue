<template>
  <div class="supply-chain-config-page">
    <div class="page-head supply-chain-status">
      <div>
        <h2 class="page-title">
          {{ t('supplyChain.title') }}
        </h2>
        <p class="page-sub">
          {{ t('supplyChain.subtitle') }}
        </p>
      </div>
      <div class="status-tags">
        <el-tag
          data-testid="supply-chain-default-state"
          :type="explicitlyEnabled ? 'success' : 'info'"
        >
          {{ explicitlyEnabled ? t('supplyChain.status.explicitlyEnabled') : t('supplyChain.status.defaultOff') }}
        </el-tag>
        <el-tag
          data-testid="supply-chain-active-binding-count"
          type="info"
        >
          {{ t('supplyChain.status.activeBindingCount', { count: effectiveBindingCount }) }}
        </el-tag>
      </div>
    </div>

    <el-alert
      v-if="!explicitlyEnabled"
      data-testid="supply-chain-default-off-notice"
      :title="t('supplyChain.defaultOffNotice')"
      type="info"
      :closable="false"
      show-icon
      class="section-gap"
    />
    <el-alert
      v-if="loadError"
      data-testid="supply-chain-load-error"
      :title="loadError"
      type="error"
      :closable="false"
      show-icon
      class="section-gap"
    >
      <el-button
        link
        type="primary"
        data-testid="supply-chain-load-retry"
        @click="loadAll"
      >
        {{ t('supplyChain.quality.retry') }}
      </el-button>
    </el-alert>

    <el-card
      class="section-gap supply-chain-quality"
      shadow="never"
      data-testid="supply-chain-quality"
    >
      <template #header>
        <div class="card-head">
          <div>
            <span class="card-title">{{ t('supplyChain.quality.title') }}</span>
            <span class="card-hint">{{ t('supplyChain.quality.hint') }}</span>
          </div>
          <el-button
            :loading="qualityLoading"
            data-testid="quality-refresh"
            @click="loadQuality"
          >
            {{ t('supplyChain.quality.refresh') }}
          </el-button>
        </div>
      </template>
      <el-alert
        v-if="qualityError"
        data-testid="quality-error"
        :title="qualityError"
        type="error"
        :closable="false"
        show-icon
      >
        <el-button
          link
          type="primary"
          @click="loadQuality"
        >
          {{ t('supplyChain.quality.retry') }}
        </el-button>
      </el-alert>
      <div
        v-else-if="qualityLoading && !qualitySummary"
        class="muted"
      >
        {{ t('supplyChain.quality.loading') }}
      </div>
      <div
        v-else-if="qualitySummary"
        class="quality-grid"
      >
        <div
          v-for="group in qualityGroups"
          :key="group.key"
          class="quality-block"
          :data-testid="`quality-${group.key}`"
        >
          <div class="quality-block-title">
            {{ group.label }}
          </div>
          <div
            v-if="!group.rows.length"
            class="muted"
          >
            {{ t('supplyChain.quality.empty') }}
          </div>
          <div
            v-for="row in group.rows"
            :key="`${group.key}-${row.key}`"
            class="quality-row"
          >
            <span>{{ qualityStatusLabel(row.key) }}</span>
            <strong>{{ row.count }}</strong>
          </div>
        </div>
      </div>
    </el-card>

    <el-card
      class="section-gap supply-chain-agents"
      shadow="never"
    >
      <template #header>
        <div class="card-head">
          <div>
            <span class="card-title">{{ t('supplyChain.agents.title') }}</span>
            <span class="card-hint">{{ t('supplyChain.agents.hint') }}</span>
          </div>
          <el-button
            type="primary"
            data-testid="agent-create-open"
            @click="openAgentCreate"
          >
            {{ t('supplyChain.agents.create') }}
          </el-button>
        </div>
      </template>
      <el-table
        v-loading="agentsLoading"
        :data="agents"
        border
        stripe
        :empty-text="t('supplyChain.agents.empty')"
        data-testid="agents-table"
      >
        <el-table-column
          prop="name"
          :label="t('supplyChain.agents.name')"
          min-width="160"
          show-overflow-tooltip
        />
        <el-table-column
          :label="t('supplyChain.agents.description')"
          min-width="180"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            {{ row.description && row.description.trim() ? row.description : t('supplyChain.common.unset') }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('supplyChain.agents.model')"
          min-width="150"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            {{ row.extraction_model && row.extraction_model.trim() ? row.extraction_model : t('supplyChain.agents.modelDefault') }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('supplyChain.agents.matchingModel')"
          min-width="150"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            <span data-testid="agent-matching-model-cell">
              {{ row.matching_model && row.matching_model.trim() ? row.matching_model : t('supplyChain.agents.matchingModelDefault') }}
            </span>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('supplyChain.agents.systemPrompt')"
          min-width="200"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            {{ row.system_prompt && row.system_prompt.trim() ? row.system_prompt : t('supplyChain.agents.promptEmpty') }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('supplyChain.agents.matchingPrompt')"
          min-width="200"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            <span data-testid="agent-matching-prompt-cell">
              {{ row.matching_prompt && row.matching_prompt.trim() ? row.matching_prompt : t('supplyChain.agents.matchingPromptEmpty') }}
            </span>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('supplyChain.agents.status')"
          width="120"
        >
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="agentStatusTagType(row.status)"
            >
              {{ statusLabel(row.status) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          prop="version"
          :label="t('supplyChain.common.version')"
          width="90"
        />
        <el-table-column
          :label="t('supplyChain.common.actions')"
          width="250"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              data-testid="agent-edit"
              :disabled="row.status === 'revoked'"
              @click="openAgentEdit(row)"
            >
              {{ t('supplyChain.agents.edit') }}
            </el-button>
            <el-button
              link
              type="primary"
              data-testid="agent-toggle"
              :disabled="row.status === 'revoked'"
              @click="openAgentToggle(row)"
            >
              {{ row.status === 'active' ? t('supplyChain.agents.disable') : t('supplyChain.agents.enable') }}
            </el-button>
            <el-button
              link
              type="danger"
              data-testid="agent-delete"
              :disabled="row.status === 'revoked'"
              @click="openAgentDelete(row)"
            >
              {{ t('supplyChain.agents.delete') }}
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-card
      class="section-gap supply-chain-scopes"
      shadow="never"
    >
      <template #header>
        <div class="card-head">
          <div>
            <span class="card-title">{{ t('supplyChain.scopes.title') }}</span>
            <span class="card-hint">{{ t('supplyChain.scopes.hint') }}</span>
          </div>
        </div>
      </template>
      <el-form
        label-width="140px"
        @submit.prevent
      >
        <el-form-item :label="t('supplyChain.scopes.selectAgent')">
          <el-select
            v-model="scopeForm.agent_id"
            filterable
            :placeholder="t('supplyChain.scopes.selectAgentPlaceholder')"
            style="width: 100%"
            data-testid="scope-agent"
            @change="handleScopeAgentChange"
          >
            <el-option
              v-for="agent in scopeAgentOptions"
              :key="agent.id"
              :label="agent.name || t('supplyChain.scopes.unknownAgentName')"
              :value="String(agent.id)"
              :disabled="agent.status === 'revoked'"
            />
          </el-select>
        </el-form-item>
        <el-form-item :label="t('supplyChain.scopes.boundAccounts')">
          <div
            class="scope-tags"
            data-testid="scope-bound-accounts"
          >
            <el-tag
              v-for="accountID in scopeBoundAccountIDs"
              :key="accountID"
              :type="isAccountDisabled(accountID) ? 'warning' : 'info'"
              size="small"
              :data-testid="`scope-bound-account-${accountID}`"
            >
              {{ accountLabel(accountID) }}
              <span v-if="isAccountDisabled(accountID)">（{{ t('supplyChain.scopes.accountDisabled') }}）</span>
            </el-tag>
            <span
              v-if="!scopeBoundAccountIDs.length"
              class="field-hint"
            >
              {{ t('supplyChain.scopes.boundAccountsEmpty') }}
            </span>
          </div>
        </el-form-item>
        <el-form-item :label="t('supplyChain.scopes.extraAccounts')">
          <div class="scope-extra-accounts">
            <el-select
              v-model="scopeForm.account_ids"
              multiple
              filterable
              clearable
              collapse-tags
              collapse-tags-tooltip
              :disabled="!scopeForm.agent_id || !scopeAccountOptions.length"
              :placeholder="t('supplyChain.scopes.extraAccountsPlaceholder')"
              style="width: 100%"
              data-testid="scope-account"
            >
              <el-option
                v-for="option in scopeAccountOptions"
                :key="option.value"
                :label="option.label"
                :value="option.value"
                :disabled="option.disabled"
              />
            </el-select>
            <div class="scope-actions">
              <el-button
                size="small"
                :disabled="!scopeForm.agent_id || !selectableScopeAccountOptions.length"
                data-testid="scope-select-all"
                @click="selectAllScopeAccounts"
              >
                {{ t('supplyChain.scopes.selectAllAvailable') }}
              </el-button>
              <span
                v-if="scopeForm.agent_id && !scopeAccountOptions.length"
                class="field-hint"
              >
                {{ t('supplyChain.scopes.emptyBindingHint') }}
              </span>
            </div>
          </div>
        </el-form-item>
        <el-form-item :label="t('supplyChain.scopes.grantReason')">
          <el-input
            v-model="scopeForm.reason"
            maxlength="500"
            show-word-limit
            :placeholder="t('supplyChain.scopes.grantReasonPlaceholder')"
            data-testid="scope-reason"
          />
        </el-form-item>
        <el-form-item :label="t('supplyChain.scopes.expiresAt')">
          <el-date-picker
            v-model="scopeForm.expires_at"
            type="datetime"
            :placeholder="t('supplyChain.scopes.expiresAtPlaceholder')"
            style="width: 100%"
            data-testid="scope-expires-at"
          />
        </el-form-item>
        <el-form-item>
          <div>
            <el-button
              type="primary"
              :loading="scopeSaving"
              data-testid="scope-submit"
              @click="submitScopeGrant"
            >
              {{ t('supplyChain.scopes.grantSubmit') }}
            </el-button>
            <span class="field-hint">{{ t('supplyChain.scopes.formHint') }}</span>
          </div>
        </el-form-item>
      </el-form>

      <el-divider />

      <div class="scope-records-head">
        <span class="card-title">{{ t('supplyChain.scopes.recordsTitle') }}</span>
        <span class="card-hint">{{ t('supplyChain.scopes.recordsHint') }}</span>
      </div>
      <el-table
        v-loading="scopesLoading"
        :data="scopeRecords"
        border
        stripe
        :empty-text="t('supplyChain.scopes.noRecords')"
        data-testid="scope-records-table"
      >
        <el-table-column
          :label="t('supplyChain.scopes.columns.agent')"
          min-width="160"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            {{ scopeAgentLabel(row) }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('supplyChain.scopes.columns.effectiveAccounts')"
          min-width="200"
        >
          <template #default="{ row }">
            <div
              class="scope-account-list"
              data-testid="scope-effective-accounts"
            >
              <el-tag
                v-for="accountID in parseIDs(row.account_ids)"
                :key="`effective-${accountID}`"
                size="small"
                :type="isAccountDisabled(accountID) ? 'warning' : 'info'"
              >
                {{ accountLabel(accountID) }}
                <span v-if="isAccountDisabled(accountID)">（{{ t('supplyChain.scopes.accountDisabled') }}）</span>
                · {{ t(scopeAccountSourceKey(row, accountID)) }}
              </el-tag>
              <span v-if="!parseIDs(row.account_ids).length">-</span>
            </div>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('supplyChain.scopes.columns.explicitAccounts')"
          min-width="160"
        >
          <template #default="{ row }">
            <div
              class="scope-account-list"
              data-testid="scope-explicit-accounts"
            >
              <el-tag
                v-for="accountID in parseIDs(row.explicit_account_ids)"
                :key="`explicit-${accountID}`"
                size="small"
                :type="isAccountDisabled(accountID) ? 'warning' : 'info'"
              >
                {{ accountLabel(accountID) }}
                <span v-if="isAccountDisabled(accountID)">（{{ t('supplyChain.scopes.accountDisabled') }}）</span>
              </el-tag>
              <span v-if="!parseIDs(row.explicit_account_ids).length">-</span>
            </div>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('supplyChain.scopes.columns.version')"
          width="90"
        >
          <template #default="{ row }">
            {{ row.version }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('supplyChain.scopes.columns.effectiveAt')"
          width="170"
        >
          <template #default="{ row }">
            {{ formatScopeTime(row.effective_at) }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('supplyChain.scopes.columns.expiresAt')"
          width="170"
        >
          <template #default="{ row }">
            {{ formatScopeTime(row.expires_at) }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('supplyChain.scopes.columns.status')"
          width="100"
        >
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="scopeStatusTagType(row.status)"
            >
              {{ statusLabel(row.status) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('supplyChain.scopes.columns.actions')"
          width="110"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              v-if="row.status === 'active'"
              link
              type="danger"
              data-testid="scope-revoke"
              @click="openScopeRevoke(row)"
            >
              {{ t('supplyChain.scopes.revoke') }}
            </el-button>
            <span v-else>-</span>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-dialog
      v-model="scopeRevokeDialog.visible"
      :title="t('supplyChain.scopes.revokeTitle')"
      width="480px"
      data-testid="scope-revoke-dialog"
    >
      <p class="dialog-hint">
        {{ t('supplyChain.scopes.revokeHint', { agent: scopeAgentLabel(scopeRevokeDialog.row || {}) }) }}
      </p>
      <el-form label-width="90px">
        <el-form-item :label="t('supplyChain.scopes.revokeReason')">
          <el-input
            v-model="scopeRevokeDialog.reason"
            maxlength="500"
            show-word-limit
            :placeholder="t('supplyChain.scopes.revokeReasonPlaceholder')"
            data-testid="scope-revoke-reason"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="scopeRevokeDialog.visible = false">
          {{ t('supplyChain.common.cancel') }}
        </el-button>
        <el-button
          type="danger"
          :loading="scopeRevokeDialog.saving"
          data-testid="scope-revoke-submit"
          @click="submitScopeRevoke"
        >
          {{ t('supplyChain.scopes.revokeSubmit') }}
        </el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="agentDialog.visible"
      :title="agentDialog.mode === 'edit' ? t('supplyChain.agents.editTitle') : t('supplyChain.agents.createTitle')"
      width="560px"
      data-testid="agent-dialog"
    >
      <el-form label-width="110px">
        <el-form-item :label="t('supplyChain.agents.name')">
          <el-input
            v-model="agentDialog.name"
            maxlength="120"
            show-word-limit
            :placeholder="t('supplyChain.agents.namePlaceholder')"
            data-testid="agent-name"
          />
        </el-form-item>
        <el-form-item :label="t('supplyChain.agents.description')">
          <el-input
            v-model="agentDialog.description"
            type="textarea"
            :rows="2"
            maxlength="1000"
            show-word-limit
            :placeholder="t('supplyChain.agents.descriptionPlaceholder')"
            data-testid="agent-description"
          />
        </el-form-item>
        <el-form-item :label="t('supplyChain.agents.status')">
          <el-select
            v-model="agentDialog.status"
            :disabled="agentDialog.mode === 'create'"
            style="width: 100%"
            data-testid="agent-status"
          >
            <el-option
              :label="t('supplyChain.status.disabled')"
              value="disabled"
            />
            <el-option
              :label="t('supplyChain.status.active')"
              value="active"
            />
          </el-select>
        </el-form-item>
        <el-form-item :label="t('supplyChain.agents.model')">
          <el-select
            v-model="agentDialog.extraction_model"
            filterable
            clearable
            :placeholder="t('supplyChain.agents.modelPlaceholder')"
            style="width: 100%"
            data-testid="agent-model"
          >
            <el-option
              :label="t('supplyChain.agents.modelDefault')"
              value=""
            />
            <el-option
              v-for="option in extractionModelSelectOptions"
              :key="option.value"
              :label="option.label"
              :value="option.value"
            />
          </el-select>
          <span class="field-hint">{{ t('supplyChain.agents.modelHint') }}</span>
          <span
            v-if="modelLoadFailed"
            class="field-hint"
            data-testid="agent-model-load-failed"
          >{{ t('supplyChain.agents.modelLoadFailed') }}</span>
        </el-form-item>
        <el-form-item :label="t('supplyChain.agents.matchingModel')">
          <el-select
            v-model="agentDialog.matching_model"
            filterable
            clearable
            :placeholder="t('supplyChain.agents.matchingModelPlaceholder')"
            style="width: 100%"
            data-testid="agent-matching-model"
          >
            <el-option
              :label="t('supplyChain.agents.matchingModelDefault')"
              value=""
            />
            <el-option
              v-for="option in matchingModelSelectOptions"
              :key="option.value"
              :label="option.label"
              :value="option.value"
            />
          </el-select>
          <span class="field-hint">{{ t('supplyChain.agents.matchingModelHint') }}</span>
        </el-form-item>
        <el-form-item :label="t('supplyChain.agents.systemPrompt')">
          <el-input
            v-model="agentDialog.system_prompt"
            type="textarea"
            :rows="5"
            maxlength="4000"
            show-word-limit
            :placeholder="t('supplyChain.agents.systemPromptPlaceholder')"
            data-testid="agent-system-prompt"
          />
          <span class="field-hint">{{ t('supplyChain.agents.systemPromptHint') }}</span>
        </el-form-item>
        <el-form-item :label="t('supplyChain.agents.matchingPrompt')">
          <el-input
            v-model="agentDialog.matching_prompt"
            type="textarea"
            :rows="4"
            maxlength="4000"
            show-word-limit
            :placeholder="t('supplyChain.agents.matchingPromptPlaceholder')"
            data-testid="agent-matching-prompt"
          />
          <span class="field-hint">{{ t('supplyChain.agents.matchingPromptHint') }}</span>
        </el-form-item>
      </el-form>
      <span
        v-if="agentDialog.mode === 'create'"
        class="field-hint"
      >{{ t('supplyChain.agents.createDefaultHint') }}</span>
      <template #footer>
        <el-button @click="agentDialog.visible = false">
          {{ t('supplyChain.common.cancel') }}
        </el-button>
        <el-button
          type="primary"
          :loading="agentDialog.saving"
          :data-testid="agentDialog.mode === 'edit' ? 'agent-edit-submit' : 'agent-create-submit'"
          @click="submitAgent"
        >
          {{ agentDialog.mode === 'edit' ? t('supplyChain.agents.editSubmit') : t('supplyChain.agents.createSubmit') }}
        </el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="agentToggleDialog.visible"
      :title="agentToggleDialog.targetStatus === 'active' ? t('supplyChain.agents.toggleTitleEnable') : t('supplyChain.agents.toggleTitleDisable')"
      width="480px"
      data-testid="agent-toggle-dialog"
    >
      <p class="dialog-hint">
        {{ agentToggleDialog.targetStatus === 'active' ? t('supplyChain.agents.toggleHintEnable') : t('supplyChain.agents.toggleHintDisable') }}
      </p>
      <template #footer>
        <el-button @click="agentToggleDialog.visible = false">
          {{ t('supplyChain.common.cancel') }}
        </el-button>
        <el-button
          type="primary"
          :loading="agentToggleDialog.saving"
          data-testid="agent-toggle-submit"
          @click="submitAgentToggle"
        >
          {{ t('supplyChain.agents.toggleSubmit') }}
        </el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="agentDeleteDialog.visible"
      :title="t('supplyChain.agents.deleteTitle')"
      width="480px"
      data-testid="agent-delete-dialog"
    >
      <p class="dialog-hint">
        {{ t('supplyChain.agents.deleteHint', { name: agentDeleteDialog.name }) }}
      </p>
      <template #footer>
        <el-button @click="agentDeleteDialog.visible = false">
          {{ t('supplyChain.common.cancel') }}
        </el-button>
        <el-button
          type="danger"
          :loading="agentDeleteDialog.saving"
          data-testid="agent-delete-submit"
          @click="submitAgentDelete"
        >
          {{ t('supplyChain.agents.deleteSubmit') }}
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { useI18n } from 'vue-i18n'
import { channelAccountApi } from '@/api/channelAccount'
import { listSystemUsers } from '@/api/systemUser'
import * as supplyChainApi from '@/api/supplyChain'

const { t, te } = useI18n({ useScope: 'global' })

function qualityStatusLabel(key) {
  const labelKey = `supplyChain.quality.status.${key}`
  return te(labelKey) ? t(labelKey) : key
}

const qualitySummary = ref(null)
const qualityLoading = ref(false)
const qualityError = ref('')
const qualityGroups = computed(() => {
  const summary = qualitySummary.value || {}
  return [
    { key: 'tasks', label: t('supplyChain.quality.tasks'), rows: summary.task_status || [] },
    { key: 'failures', label: t('supplyChain.quality.failures'), rows: summary.task_failures || [] },
    { key: 'match', label: t('supplyChain.quality.match'), rows: [...(summary.match_trigger_status || []), ...(summary.match_state_status || [])] },
    { key: 'pairs', label: t('supplyChain.quality.pairs'), rows: [...(summary.pair_fit_class || []), ...(summary.pair_status || [])] },
    { key: 'items', label: t('supplyChain.quality.items'), rows: summary.item_status || [] },
    { key: 'notifications', label: t('supplyChain.quality.notifications'), rows: summary.notification_status || [] },
    { key: 'deliveries', label: t('supplyChain.quality.deliveries'), rows: [...(summary.delivery_status || []), ...(summary.delivery_failures || [])] },
    { key: 'actions', label: t('supplyChain.quality.actions'), rows: summary.employee_actions || [] }
  ]
})
async function loadQuality() {
  qualityLoading.value = true
  qualityError.value = ''
  try {
    qualitySummary.value = await supplyChainApi.getSupplyChainQualitySummary() || null
  } catch (error) {
    qualityError.value = resolveErrorText(error, 'supplyChain.quality.loadFailed')
  } finally {
    qualityLoading.value = false
  }
}
const loadError = ref('')
const agents = ref([])
const agentModelOptions = ref([])
const modelLoadFailed = ref(false)
const bindings = ref([])
const accounts = ref([])
const employees = ref([])
const agentsLoading = ref(false)
const bindingsLoading = ref(false)
const scopesLoading = ref(false)
const scopeSaving = ref(false)
const scopeRecords = ref([])

const agentDialog = reactive({
  visible: false,
  saving: false,
  mode: 'create',
  agent: null,
  name: '',
  description: '',
  extraction_model: '',
  matching_model: '',
  status: 'disabled',
  system_prompt: '',
  matching_prompt: ''
})
const agentToggleDialog = reactive({ visible: false, saving: false, agent: null, targetStatus: 'active' })
const agentDeleteDialog = reactive({ visible: false, saving: false, id: null, name: '', version: 0 })
const scopeForm = reactive({ agent_id: '', account_ids: [], reason: '', expires_at: null })
const scopeRevokeDialog = reactive({ visible: false, saving: false, row: null, reason: '' })

const accountById = computed(() => new Map(accounts.value.map(account => [String(account.id), account])))
const employeeById = computed(() => new Map(employees.value.map(employee => [String(employee.id), employee])))
const agentById = computed(() => new Map(agents.value.map(agent => [String(agent.id), agent])))
const bindingByAccount = computed(() => new Map(bindings.value.map(binding => [String(binding.channel_account_id), binding])))
const extractionModelSelectOptions = computed(() => buildModelSelectOptions(agentDialog.extraction_model))
const matchingModelSelectOptions = computed(() => buildModelSelectOptions(agentDialog.matching_model))

function buildModelSelectOptions(value) {
  const selected = String(value || '').trim()
  if (!selected || agentModelOptions.value.some(option => option.value === selected)) return agentModelOptions.value
  return [...agentModelOptions.value, { value: selected, label: selected }]
}

const effectiveBindingCount = computed(() => bindings.value.filter(binding => {
  const agent = agentById.value.get(String(binding.agent_id))
  return !!binding.enabled && agent?.status === 'active'
}).length)
const explicitlyEnabled = computed(() => effectiveBindingCount.value > 0)

function normalizeList(payload) {
  if (Array.isArray(payload)) return payload
  if (Array.isArray(payload?.list)) return payload.list
  if (Array.isArray(payload?.data?.list)) return payload.data.list
  if (Array.isArray(payload?.data)) return payload.data
  return []
}

function resolveErrorText(error, fallbackKey) {
  const status = error?.status || error?.response?.status
  const message = typeof error?.message === 'string' ? error.message.trim() : ''
  if (status === 403 || status === 401) {
    return message || t('supplyChain.errors.permissionDenied')
  }
  return message || t(fallbackKey)
}

function parseIDs(value) {
  if (Array.isArray(value)) return value.map(item => String(item))
  if (typeof value === 'string' && value.trim()) {
    try {
      const parsed = JSON.parse(value)
      if (Array.isArray(parsed)) return parsed.map(item => String(item))
    } catch {
      return value.split(',').map(item => item.trim()).filter(Boolean)
    }
  }
  return []
}

function accountLabel(id) {
  if (id === null || id === undefined || id === '') return t('supplyChain.common.unset')
  const accountID = String(id)
  const binding = bindingByAccount.value.get(accountID)
  const account = accountById.value.get(accountID)
  const bindingName = String(binding?.account_name || '').trim()
  const accountName = String(account?.name || '').trim()
  const name = bindingName || accountName
  return name || t('supplyChain.common.unset')
}

function accountStatusFor(id) {
  const accountID = String(id)
  const account = accountById.value.get(accountID)
  if (account?.status !== undefined && account?.status !== null) {
    return Number(account.status)
  }
  const binding = bindingByAccount.value.get(accountID)
  if (binding?.account_status !== undefined && binding?.account_status !== null) {
    return Number(binding.account_status)
  }
  return 1
}

function isAccountDisabled(id) {
  return accountStatusFor(id) !== 1
}

function accountOwnerLabel(account) {
  const ids = parseIDs(account?.owner_user_ids ?? account?.ownerUserIDs)
  const names = ids.map(id => {
    const employee = employeeById.value.get(String(id))
    return employee?.real_name || employee?.username || employee?.nickname || t('supplyChain.bindings.ownerUnset')
  })
  if (names.length) return names.join('、')
  if (Array.isArray(account?.owner_names) && account.owner_names.length) return account.owner_names.join('、')
  return t('supplyChain.bindings.ownerUnset')
}

const scopeAgentOptions = computed(() => {
  const seen = new Set()
  const options = []
  for (const agent of agents.value) {
    const agentID = String(agent?.id ?? '')
    if (!agentID || seen.has(agentID)) continue
    seen.add(agentID)
    options.push(agent)
  }
  return options
})

const scopeBoundAccountIDs = computed(() => {
  if (!scopeForm.agent_id) return []
  const ids = []
  const seen = new Set()
  for (const binding of bindings.value) {
    const accountID = String(binding.channel_account_id ?? '')
    if (!accountID || seen.has(accountID)) continue
    if (!binding.enabled || String(binding.agent_id) !== String(scopeForm.agent_id)) continue
    seen.add(accountID)
    ids.push(accountID)
  }
  return ids.sort()
})

const scopeAccountOptions = computed(() => {
  if (!scopeForm.agent_id) return []
  const selectedAgentID = String(scopeForm.agent_id)
  const seen = new Set()
  const options = []
  for (const account of accounts.value) {
    const accountID = String(account?.id ?? '')
    if (!accountID || seen.has(accountID)) continue
    seen.add(accountID)
    const baseLabel = `${accountLabel(accountID)} · ${accountOwnerLabel(account)}`
    if (Number(account?.status ?? 1) !== 1) {
      options.push({
        value: accountID,
        label: `${baseLabel} · ${t('supplyChain.scopes.optionHints.disabledAccount')}`,
        disabled: true
      })
      continue
    }
    const binding = bindingByAccount.value.get(accountID)
    if (binding && String(binding.agent_id ?? '') === selectedAgentID) {
      if (binding.enabled) {
        options.push({
          value: accountID,
          label: `${baseLabel} · ${t('supplyChain.scopes.optionHints.autoIncluded')}`,
          disabled: true
        })
        continue
      }
      options.push({
        value: accountID,
        label: `${baseLabel} · ${t('supplyChain.scopes.optionHints.ownBindingDisabled')}`,
        disabled: false
      })
      continue
    }
    if (binding && binding.enabled) {
      options.push({
        value: accountID,
        label: `${baseLabel} · ${t('supplyChain.scopes.optionHints.otherAgentEnabled')}`,
        disabled: false
      })
      continue
    }
    if (binding && !binding.enabled) {
      options.push({
        value: accountID,
        label: `${baseLabel} · ${t('supplyChain.scopes.optionHints.otherBindingDisabled')}`,
        disabled: false
      })
      continue
    }
    options.push({ value: accountID, label: baseLabel, disabled: false })
  }
  return options
})

const selectableScopeAccountOptions = computed(() => scopeAccountOptions.value.filter(option => !option.disabled))

function statusLabel(status) {
  const key = `supplyChain.status.${status || 'disabled'}`
  return t(key)
}

function agentStatusTagType(status) {
  if (status === 'active') return 'success'
  if (status === 'revoked') return 'danger'
  return 'info'
}

function scopeStatusTagType(status) {
  if (status === 'active') return 'success'
  if (status === 'revoked') return 'danger'
  return 'info'
}

function scopeAgentLabel(row) {
  if (!row) return '-'
  const name = row.agent_name || agentById.value.get(String(row.agent_id))?.name
  if (name) return name
  return t('supplyChain.scopes.unknownAgentName')
}

function scopeAccountSourceKey(row, accountID) {
  const normalizedID = String(accountID)
  if (parseIDs(row?.explicit_account_ids).includes(normalizedID)) {
    return 'supplyChain.scopes.accountSources.explicit'
  }
  const binding = bindingByAccount.value.get(normalizedID)
  if (binding && binding.enabled && String(binding.agent_id) === String(row?.agent_id)) {
    return 'supplyChain.scopes.accountSources.bound'
  }
  return 'supplyChain.scopes.accountSources.authorized'
}

function formatScopeTime(value) {
  if (!value) return '-'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return String(value)
  return date.toLocaleString()
}

function handleScopeAgentChange() {
  scopeForm.account_ids = []
}

function selectAllScopeAccounts() {
  scopeForm.account_ids = selectableScopeAccountOptions.value.map(option => option.value)
}

async function loadAgentModels() {
  modelLoadFailed.value = false
  try {
    const payload = await supplyChainApi.listSupplyChainAgentModels()
    const seen = new Set()
    agentModelOptions.value = normalizeList(payload)
      .filter(option => option && option.enabled && String(option.model || '').trim())
      .reduce((options, option) => {
        const value = String(option.model).trim()
        if (seen.has(value)) return options
        seen.add(value)
        options.push({ value, label: value })
        return options
      }, [])
  } catch {
    agentModelOptions.value = []
    modelLoadFailed.value = true
  }
}

async function loadAgents() {
  agentsLoading.value = true
  try {
    agents.value = normalizeList(await supplyChainApi.listSupplyChainAgents())
  } finally {
    agentsLoading.value = false
  }
}

async function loadBindings() {
  bindingsLoading.value = true
  try {
    bindings.value = normalizeList(await supplyChainApi.listSupplyChainBindings())
  } finally {
    bindingsLoading.value = false
  }
}

async function loadScopes() {
  scopesLoading.value = true
  try {
    scopeRecords.value = normalizeList(await supplyChainApi.listSupplyChainMatchScopes())
  } finally {
    scopesLoading.value = false
  }
}

async function loadManagedAccounts() {
  const pageSize = 200
  const collected = []
  let offset = 0
  let total = null
  for (;;) {
    const payload = await channelAccountApi.managedAccounts({ limit: pageSize, offset })
    const page = normalizeList(payload)
    if (!page.length) break
    collected.push(...page)
    const reportedTotal = Number(payload?.total ?? payload?.data?.total)
    if (Number.isFinite(reportedTotal)) total = reportedTotal
    if (total !== null ? collected.length >= total : page.length < pageSize) break
    offset += page.length
  }
  return collected
}

async function loadOptions() {
  const [accountResult, employeeResult] = await Promise.all([
    loadManagedAccounts(),
    listSystemUsers({ page: 1, size: 200 })
  ])
  accounts.value = accountResult
  employees.value = normalizeList(employeeResult)
}

async function loadAll() {
  loadError.value = ''
  const results = await Promise.allSettled([loadAgents(), loadAgentModels(), loadBindings(), loadScopes(), loadOptions()])
  const failure = results.find(result => result.status === 'rejected')
  if (failure) loadError.value = resolveErrorText(failure.reason, 'supplyChain.errors.loadFailed')
}

function openAgentCreate() {
  Object.assign(agentDialog, {
    visible: true, saving: false, mode: 'create', agent: null,
    name: '', description: '', extraction_model: '', matching_model: '', status: 'disabled', system_prompt: '', matching_prompt: ''
  })
}

function openAgentEdit(row) {
  Object.assign(agentDialog, {
    visible: true,
    saving: false,
    mode: 'edit',
    agent: row,
    name: row.name || '',
    description: row.description || '',
    extraction_model: row.extraction_model || '',
    matching_model: row.matching_model || '',
    status: row.status === 'active' ? 'active' : 'disabled',
    system_prompt: row.system_prompt || '',
    matching_prompt: row.matching_prompt || ''
  })
}

function validateAgentDialog() {
  const name = agentDialog.name.trim()
  const description = String(agentDialog.description || '').trim()
  const extractionModel = String(agentDialog.extraction_model || '').trim()
  const matchingModel = String(agentDialog.matching_model || '').trim()
  const systemPrompt = agentDialog.system_prompt.trim()
  const matchingPrompt = String(agentDialog.matching_prompt || '').trim()
  if (!name) {
    ElMessage.warning(t('supplyChain.agents.validationName'))
    return null
  }
  if (Array.from(description).length > 1000 || description.includes('\u0000')) {
    ElMessage.warning(t('supplyChain.agents.validationDescription'))
    return null
  }
  if (Array.from(matchingModel).length > 128 || matchingModel.includes('\u0000')) {
    ElMessage.warning(t('supplyChain.agents.validationMatchingModel'))
    return null
  }
  if (Array.from(systemPrompt).length > 4000 || systemPrompt.includes('\u0000')) {
    ElMessage.warning(t('supplyChain.agents.validationPrompt'))
    return null
  }
  if (Array.from(matchingPrompt).length > 4000 || matchingPrompt.includes('\u0000')) {
    ElMessage.warning(t('supplyChain.agents.validationMatchingPrompt'))
    return null
  }
  return { name, description, extractionModel, matchingModel, systemPrompt, matchingPrompt }
}

async function submitAgent() {
  const validated = validateAgentDialog()
  if (!validated) return
  agentDialog.saving = true
  try {
    if (agentDialog.mode === 'edit') {
      const row = agentDialog.agent
      await supplyChainApi.updateSupplyChainAgent({
        agent_id: row.id,
        name: validated.name,
        description: validated.description,
        extraction_model: validated.extractionModel,
        matching_model: validated.matchingModel,
        status: agentDialog.status,
        expected_version: Number(row.version),
        system_prompt: validated.systemPrompt,
        matching_prompt: validated.matchingPrompt
      })
      ElMessage.success(t('supplyChain.agents.editSuccess'))
    } else {
      await supplyChainApi.createSupplyChainAgent({
        name: validated.name,
        description: validated.description,
        extraction_model: validated.extractionModel,
        matching_model: validated.matchingModel,
        status: 'disabled',
        system_prompt: validated.systemPrompt,
        matching_prompt: validated.matchingPrompt
      })
      ElMessage.success(t('supplyChain.agents.createSuccess'))
    }
    agentDialog.visible = false
    await loadAgents().catch(() => {})
  } catch (error) {
    ElMessage.error(resolveErrorText(error, 'supplyChain.errors.operationFailed'))
  } finally {
    agentDialog.saving = false
  }
}

function openAgentToggle(row) {
  agentToggleDialog.agent = row
  agentToggleDialog.targetStatus = row.status === 'active' ? 'disabled' : 'active'
  agentToggleDialog.visible = true
}

async function submitAgentToggle() {
  const row = agentToggleDialog.agent
  if (!row) return
  agentToggleDialog.saving = true
  try {
    await supplyChainApi.updateSupplyChainAgent({
      agent_id: row.id,
      name: row.name,
      status: agentToggleDialog.targetStatus,
      expected_version: Number(row.version)
    })
    ElMessage.success(t('supplyChain.agents.toggleSuccess'))
    agentToggleDialog.visible = false
    await loadAgents().catch(() => {})
  } catch (error) {
    ElMessage.error(resolveErrorText(error, 'supplyChain.errors.operationFailed'))
  } finally {
    agentToggleDialog.saving = false
  }
}

function openAgentDelete(row) {
  Object.assign(agentDeleteDialog, {
    visible: true,
    saving: false,
    id: row.id,
    name: row.name || t('supplyChain.scopes.unknownAgentName'),
    version: row.version
  })
}

async function submitAgentDelete() {
  agentDeleteDialog.saving = true
  try {
    await supplyChainApi.deleteSupplyChainAgent({
      agent_id: agentDeleteDialog.id,
      expected_version: Number(agentDeleteDialog.version)
    })
    ElMessage.success(t('supplyChain.agents.deleteSuccess'))
    agentDeleteDialog.visible = false
    await loadAgents().catch(() => {})
  } catch (error) {
    ElMessage.error(resolveErrorText(error, 'supplyChain.errors.operationFailed'))
  } finally {
    agentDeleteDialog.saving = false
  }
}

async function submitScopeGrant() {
  const agentID = String(scopeForm.agent_id || '').trim()
  if (!agentID) {
    ElMessage.warning(t('supplyChain.scopes.validationAgent'))
    return
  }
  const availableExtraIDs = new Set(selectableScopeAccountOptions.value.map(option => option.value))
  const accountIDs = scopeForm.account_ids.map(id => String(id)).filter(id => availableExtraIDs.has(id))
  if (!scopeBoundAccountIDs.value.length && !accountIDs.length) {
    ElMessage.warning(t('supplyChain.scopes.validationAccounts'))
    return
  }
  const reason = scopeForm.reason.trim()
  if (!reason) {
    ElMessage.warning(t('supplyChain.scopes.validationReason'))
    return
  }
  scopeSaving.value = true
  try {
    await supplyChainApi.grantSupplyChainMatchScope({
      agent_id: Number(agentID),
      account_ids: accountIDs,
      reason,
      expires_at: scopeForm.expires_at ? new Date(scopeForm.expires_at).toISOString() : null
    })
    ElMessage.success(t('supplyChain.scopes.grantSuccess'))
    scopeForm.account_ids = []
    scopeForm.reason = ''
    scopeForm.expires_at = null
    await Promise.allSettled([loadScopes(), loadBindings()])
  } catch (error) {
    ElMessage.error(resolveErrorText(error, 'supplyChain.errors.operationFailed'))
  } finally {
    scopeSaving.value = false
  }
}

function openScopeRevoke(row) {
  scopeRevokeDialog.row = row
  scopeRevokeDialog.reason = ''
  scopeRevokeDialog.visible = true
}

async function submitScopeRevoke() {
  const row = scopeRevokeDialog.row
  if (!row) return
  const reason = scopeRevokeDialog.reason.trim()
  if (!reason) {
    ElMessage.warning(t('supplyChain.scopes.validationRevokeReason'))
    return
  }
  scopeRevokeDialog.saving = true
  try {
    await supplyChainApi.revokeSupplyChainMatchScope(row.id, {
      reason,
      version: Number(row.version)
    })
    ElMessage.success(t('supplyChain.scopes.revokeSuccess'))
    scopeRevokeDialog.visible = false
    await Promise.allSettled([loadScopes(), loadBindings()])
  } catch (error) {
    ElMessage.error(resolveErrorText(error, 'supplyChain.errors.operationFailed'))
  } finally {
    scopeRevokeDialog.saving = false
  }
}

onMounted(() => {
  loadAll()
  loadQuality()
})
</script>

<style scoped>
.supply-chain-config-page { padding: 16px; }
.page-head { display: flex; justify-content: space-between; align-items: flex-start; gap: 16px; flex-wrap: wrap; }
.page-title { margin: 0; font-size: 20px; }
.page-sub { margin: 6px 0 0; color: #909399; font-size: 13px; }
.status-tags { display: flex; gap: 8px; flex-wrap: wrap; }
.section-gap { margin-top: 16px; }
.card-head { display: flex; justify-content: space-between; align-items: center; gap: 12px; flex-wrap: wrap; }
.card-title { font-weight: 600; }
 .card-hint { margin-left: 12px; color: #909399; font-size: 12px; }
.quality-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(220px, 100%), 1fr)); gap: 12px; }
.quality-block { border: 1px solid #ebeef5; border-radius: 6px; padding: 10px; min-width: 0; }
.quality-block-title { font-weight: 600; margin-bottom: 6px; }
.quality-row { display: flex; justify-content: space-between; gap: 8px; font-size: 13px; padding: 2px 0; overflow-wrap: anywhere; }
.muted { color: #909399; font-size: 12px; }
.field-hint { display: block; margin-top: 4px; color: #909399; font-size: 12px; }
.dialog-hint { margin: 0 0 12px; color: #606266; font-size: 13px; }
.scope-tags { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
.scope-account-list { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
.scope-extra-accounts { width: 100%; }
.scope-actions { display: flex; align-items: center; gap: 10px; margin-top: 8px; }
.scope-records-head { display: flex; align-items: baseline; gap: 12px; margin-bottom: 12px; flex-wrap: wrap; }
</style>
