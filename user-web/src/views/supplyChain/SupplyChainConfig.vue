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
          :type="explicitlyEnabled ? 'warning' : 'info'"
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
    />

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
          prop="id"
          :label="t('supplyChain.common.id')"
          width="80"
        />
        <el-table-column
          prop="name"
          :label="t('supplyChain.agents.name')"
          min-width="160"
          show-overflow-tooltip
        />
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
          width="210"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              data-testid="agent-toggle"
              @click="openAgentToggle(row)"
            >
              {{ row.status === 'active' ? t('supplyChain.agents.disable') : t('supplyChain.agents.enable') }}
            </el-button>
            <el-button
              link
              type="danger"
              data-testid="agent-delete"
              @click="openAgentDelete(row)"
            >
              {{ t('supplyChain.agents.delete') }}
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-card
      class="section-gap supply-chain-bindings"
      shadow="never"
    >
      <template #header>
        <div class="card-head">
          <div>
            <span class="card-title">{{ t('supplyChain.bindings.title') }}</span>
            <span class="card-hint">{{ t('supplyChain.bindings.hint') }}</span>
          </div>
          <el-button
            type="primary"
            data-testid="binding-create-open"
            @click="openBindingCreate"
          >
            {{ t('supplyChain.bindings.create') }}
          </el-button>
        </div>
      </template>
      <el-table
        v-loading="bindingsLoading"
        :data="bindings"
        border
        stripe
        :empty-text="t('supplyChain.bindings.empty')"
        data-testid="bindings-table"
      >
        <el-table-column
          :label="t('supplyChain.bindings.account')"
          min-width="160"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            {{ accountLabel(row.channel_account_id) }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('supplyChain.bindings.agent')"
          min-width="160"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            {{ agentLabel(row.agent_id) }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('supplyChain.bindings.enabled')"
          width="120"
        >
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="row.enabled ? 'success' : 'info'"
            >
              {{ row.enabled ? t('supplyChain.status.enabled') : t('supplyChain.status.notEnabled') }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('supplyChain.bindings.group')"
          min-width="180"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            {{ row.account_group_id || t('supplyChain.common.unset') }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('supplyChain.bindings.groupVersion')"
          width="130"
        >
          <template #default="{ row }">
            {{ row.account_group_version ?? 0 }}
          </template>
        </el-table-column>
        <el-table-column
          prop="version"
          :label="t('supplyChain.common.version')"
          width="90"
        />
        <el-table-column
          :label="t('supplyChain.common.actions')"
          width="240"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              data-testid="binding-preview"
              @click="openBindingPreview(row)"
            >
              {{ t('supplyChain.bindings.preview') }}
            </el-button>
            <el-button
              link
              type="primary"
              data-testid="binding-edit"
              @click="openBindingEdit(row)"
            >
              {{ t('supplyChain.bindings.edit') }}
            </el-button>
            <el-button
              link
              type="primary"
              data-testid="binding-group"
              @click="openGroupFromBinding(row)"
            >
              {{ t('supplyChain.bindings.configureGroup') }}
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-card
      class="section-gap supply-chain-notification-group"
      shadow="never"
    >
      <template #header>
        <div class="card-head">
          <div>
            <span class="card-title">{{ t('supplyChain.group.title') }}</span>
            <span class="card-hint">{{ t('supplyChain.group.hint') }}</span>
          </div>
        </div>
      </template>
      <el-form
        :model="groupForm"
        label-width="170px"
        data-testid="notification-group-form"
        @submit.prevent
      >
        <el-form-item :label="t('supplyChain.group.groupId')">
          <el-input
            v-model="groupForm.group_id"
            data-testid="group-id"
            :placeholder="t('supplyChain.group.groupIdPlaceholder')"
          />
        </el-form-item>
        <el-form-item
          :label="t('supplyChain.group.expectedVersion')"
          required
        >
          <el-input
            v-model="groupForm.expected_version"
            data-testid="group-expected-version"
            type="number"
            min="1"
          />
        </el-form-item>
        <el-form-item
          :label="t('supplyChain.group.accounts')"
          required
        >
          <el-select
            v-model="groupForm.channel_account_ids"
            data-testid="group-accounts"
            multiple
            filterable
            :loading="optionsLoading"
            :placeholder="t('supplyChain.group.accountsPlaceholder')"
            style="width: 100%"
          >
            <el-option
              v-for="account in accounts"
              :key="account.id"
              :label="accountOptionLabel(account)"
              :value="String(account.id)"
            />
          </el-select>
        </el-form-item>
        <el-form-item
          :label="t('supplyChain.group.employees')"
          required
        >
          <el-select
            v-model="groupForm.employee_user_ids"
            data-testid="group-employees"
            multiple
            filterable
            :loading="optionsLoading"
            :placeholder="t('supplyChain.group.employeesPlaceholder')"
            style="width: 100%"
          >
            <el-option
              v-for="employee in employees"
              :key="employee.id"
              :label="employeeOptionLabel(employee)"
              :value="Number(employee.id)"
            />
          </el-select>
        </el-form-item>
        <el-form-item
          :label="t('supplyChain.group.reason')"
          required
        >
          <el-input
            v-model="groupForm.reason"
            data-testid="group-reason"
            :placeholder="t('supplyChain.group.reasonPlaceholder')"
          />
        </el-form-item>
        <div class="form-footer">
          <span
            data-testid="group-options-summary"
            class="card-hint"
          >
            {{ t('supplyChain.group.optionsSummary', { accounts: accounts.length, employees: employees.length }) }}
          </span>
          <el-button
            type="primary"
            :loading="groupSaving"
            data-testid="group-submit"
            @click="submitGroup"
          >
            {{ t('supplyChain.group.submit') }}
          </el-button>
        </div>
      </el-form>
      <el-alert
        v-if="savedGroup"
        data-testid="group-saved-result"
        type="success"
        :closable="false"
        :title="t('supplyChain.group.savedResult', { group: savedGroup.group_id || '-', version: savedGroup.version ?? '-' })"
        class="section-top-gap"
      />
    </el-card>

    <el-card
      class="section-gap supply-chain-notification-group-list"
      shadow="never"
    >
      <template #header>
        <div class="card-head">
          <div>
            <span class="card-title">{{ t('supplyChain.group.listTitle') }}</span>
            <span class="card-hint">{{ t('supplyChain.group.listHint') }}</span>
          </div>
          <el-button
            type="primary"
            :loading="groupsLoading"
            data-testid="group-list-refresh"
            @click="loadNotificationGroups"
          >
            {{ t('supplyChain.group.listRefresh') }}
          </el-button>
        </div>
      </template>
      <el-alert
        v-if="groupsError"
        data-testid="group-list-error"
        :title="groupsError"
        type="error"
        :closable="false"
        show-icon
        class="section-gap"
      />
      <el-table
        v-loading="groupsLoading"
        :data="notificationGroups"
        border
        stripe
        :empty-text="t('supplyChain.group.listEmpty')"
        data-testid="group-list-table"
      >
        <el-table-column
          :label="t('supplyChain.group.groupId')"
          min-width="180"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            {{ row.group_id || row.id || t('supplyChain.common.unset') }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('supplyChain.common.version')"
          width="100"
        >
          <template #default="{ row }">
            {{ row.version ?? t('supplyChain.common.unset') }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('supplyChain.group.accounts')"
          min-width="200"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            {{ scopeAccountLabels(row.channel_account_ids || []) }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('supplyChain.group.employees')"
          min-width="180"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            {{ employeeListLabel(row.employee_user_ids) }}
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-card
      class="section-gap supply-chain-match-scopes"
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
      <div class="form-title">
        {{ t('supplyChain.scopes.formTitle') }}
      </div>
      <el-form
        :model="scopeForm"
        label-width="170px"
        data-testid="scope-grant-form"
        @submit.prevent
      >
        <el-form-item
          :label="t('supplyChain.scopes.grantGroupId')"
          required
        >
          <el-input
            v-model="scopeForm.group_id"
            data-testid="scope-group-id"
            :placeholder="t('supplyChain.scopes.grantGroupIdPlaceholder')"
          />
        </el-form-item>
        <el-form-item
          :label="t('supplyChain.scopes.grantGroupVersion')"
          required
        >
          <el-input
            v-model="scopeForm.group_version"
            data-testid="scope-group-version"
            type="number"
            min="1"
          />
        </el-form-item>
        <el-form-item
          :label="t('supplyChain.scopes.grantAccounts')"
          required
        >
          <el-select
            v-model="scopeForm.account_ids"
            data-testid="scope-accounts"
            multiple
            filterable
            :loading="optionsLoading"
            :placeholder="t('supplyChain.scopes.grantAccountsPlaceholder')"
            style="width: 100%"
          >
            <el-option
              v-for="account in accounts"
              :key="account.id"
              :label="accountOptionLabel(account)"
              :value="String(account.id)"
            />
          </el-select>
        </el-form-item>
        <el-form-item
          :label="t('supplyChain.scopes.grantVersion')"
          required
        >
          <el-input
            v-model="scopeForm.version"
            data-testid="scope-version"
            type="number"
            min="1"
          />
        </el-form-item>
        <el-form-item :label="t('supplyChain.scopes.grantExpiresAt')">
          <el-date-picker
            v-model="scopeForm.expires_at"
            data-testid="scope-expires"
            type="datetime"
            :placeholder="t('supplyChain.scopes.grantExpiresAt')"
            style="width: 100%"
          />
        </el-form-item>
        <el-form-item
          :label="t('supplyChain.scopes.grantReason')"
          required
        >
          <el-input
            v-model="scopeForm.reason"
            data-testid="scope-reason"
            :placeholder="t('supplyChain.scopes.grantReasonPlaceholder')"
          />
        </el-form-item>
        <div class="form-footer">
          <el-button
            type="primary"
            :loading="scopeSaving"
            data-testid="scope-grant-submit"
            @click="submitScopeGrant"
          >
            {{ t('supplyChain.scopes.grantSubmit') }}
          </el-button>
        </div>
      </el-form>

      <div class="form-title section-top-gap">
        {{ t('supplyChain.scopes.listTitle') }}
      </div>
      <el-table
        v-loading="scopesLoading"
        :data="scopes"
        border
        stripe
        :empty-text="t('supplyChain.scopes.empty')"
        data-testid="scopes-table"
      >
        <el-table-column
          prop="id"
          :label="t('supplyChain.scopes.id')"
          min-width="180"
          show-overflow-tooltip
        />
        <el-table-column
          prop="granted_to_group_id"
          :label="t('supplyChain.scopes.groupId')"
          min-width="150"
          show-overflow-tooltip
        />
        <el-table-column
          prop="group_version"
          :label="t('supplyChain.scopes.groupVersion')"
          width="120"
        />
        <el-table-column
          :label="t('supplyChain.scopes.accounts')"
          min-width="200"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            {{ scopeAccountLabels(row.account_ids) }}
          </template>
        </el-table-column>
        <el-table-column
          prop="version"
          :label="t('supplyChain.scopes.version')"
          width="100"
        />
        <el-table-column
          :label="t('supplyChain.scopes.status')"
          width="110"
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
          :label="t('supplyChain.scopes.expiresAt')"
          min-width="170"
        >
          <template #default="{ row }">
            {{ formatDateTime(row.expires_at) }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('supplyChain.common.actions')"
          width="100"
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
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-dialog
      v-model="agentDialog.visible"
      :title="t('supplyChain.agents.createTitle')"
      width="min(560px, 94vw)"
    >
      <div data-testid="agent-create-dialog">
        <el-form
          label-width="110px"
          @submit.prevent
        >
          <el-form-item
            :label="t('supplyChain.agents.name')"
            required
          >
            <el-input
              v-model="agentDialog.name"
              data-testid="agent-name"
              :placeholder="t('supplyChain.agents.namePlaceholder')"
            />
          </el-form-item>
          <el-form-item
            :label="t('supplyChain.common.reason')"
            required
          >
            <el-input
              v-model="agentDialog.reason"
              data-testid="agent-reason"
              :placeholder="t('supplyChain.common.reasonPlaceholder')"
            />
          </el-form-item>
        </el-form>
        <p class="card-hint">
          {{ t('supplyChain.agents.createDefaultHint') }}
        </p>
      </div>
      <template #footer>
        <el-button @click="agentDialog.visible = false">
          {{ t('supplyChain.common.cancel') }}
        </el-button>
        <el-button
          type="primary"
          :loading="agentDialog.saving"
          data-testid="agent-create-submit"
          @click="submitAgentCreate"
        >
          {{ t('supplyChain.agents.createSubmit') }}
        </el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="agentToggleDialog.visible"
      :title="agentToggleDialog.targetStatus === 'active' ? t('supplyChain.agents.toggleTitleEnable') : t('supplyChain.agents.toggleTitleDisable')"
      width="min(560px, 94vw)"
    >
      <div data-testid="agent-toggle-dialog">
        <p class="card-hint">
          {{ agentToggleDialog.targetStatus === 'active' ? t('supplyChain.agents.toggleHintEnable') : t('supplyChain.agents.toggleHintDisable') }}
        </p>
        <el-form
          label-width="110px"
          @submit.prevent
        >
          <el-form-item
            :label="t('supplyChain.common.reason')"
            required
          >
            <el-input
              v-model="agentToggleDialog.reason"
              data-testid="agent-toggle-reason"
              :placeholder="t('supplyChain.common.reasonPlaceholder')"
            />
          </el-form-item>
        </el-form>
      </div>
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
      v-model="bindingDialog.visible"
      :title="bindingDialog.mode === 'create' ? t('supplyChain.bindings.createTitle') : t('supplyChain.bindings.editTitle')"
      width="min(600px, 94vw)"
    >
      <div data-testid="binding-dialog">
        <el-form
          label-width="150px"
          @submit.prevent
        >
          <el-form-item
            :label="t('supplyChain.bindings.account')"
            required
          >
            <el-select
              v-if="bindingDialog.mode === 'create'"
              v-model="bindingDialog.channel_account_id"
              data-testid="binding-account"
              filterable
              :placeholder="t('supplyChain.bindings.accountPlaceholder')"
              style="width: 100%"
            >
              <el-option
                v-for="account in unboundAccounts"
                :key="account.id"
                :label="accountOptionLabel(account)"
                :value="String(account.id)"
              />
            </el-select>
            <span
              v-else
              data-testid="binding-account-label"
            >{{ accountLabel(bindingDialog.channel_account_id) }}</span>
          </el-form-item>
          <el-form-item
            :label="t('supplyChain.bindings.agent')"
            required
          >
            <el-select
              v-model="bindingDialog.agent_id"
              data-testid="binding-agent"
              filterable
              :placeholder="t('supplyChain.bindings.agentPlaceholder')"
              style="width: 100%"
            >
              <el-option
                v-for="agent in agents"
                :key="agent.id"
                :label="agent.name"
                :value="Number(agent.id)"
              />
            </el-select>
          </el-form-item>
          <el-form-item :label="t('supplyChain.bindings.enabled')">
            <el-switch
              v-model="bindingDialog.enabled"
              data-testid="binding-enabled"
              :disabled="bindingDialog.mode === 'create'"
            />
            <span
              v-if="bindingDialog.mode === 'create'"
              class="card-hint field-hint"
            >
              {{ t('supplyChain.bindings.defaultDisabledHint') }}
            </span>
          </el-form-item>
          <el-form-item
            :label="t('supplyChain.common.reason')"
            required
          >
            <el-input
              v-model="bindingDialog.reason"
              data-testid="binding-reason"
              :placeholder="t('supplyChain.common.reasonPlaceholder')"
            />
          </el-form-item>
          <p
            v-if="bindingDialog.mode === 'edit'"
            class="card-hint"
          >
            {{ t('supplyChain.bindings.expectedVersion', { version: bindingDialog.expected_version }) }}
          </p>
        </el-form>
      </div>
      <template #footer>
        <el-button @click="bindingDialog.visible = false">
          {{ t('supplyChain.common.cancel') }}
        </el-button>
        <el-button
          type="primary"
          :loading="bindingDialog.saving"
          data-testid="binding-submit"
          @click="submitBinding"
        >
          {{ t('supplyChain.bindings.submit') }}
        </el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="previewDialog.visible"
      :title="t('supplyChain.bindings.previewTitle')"
      width="min(600px, 94vw)"
    >
      <div
        v-loading="previewDialog.loading"
        data-testid="binding-preview-dialog"
      >
        <template v-if="previewDialog.result">
          <p>
            <span class="detail-label">{{ t('supplyChain.bindings.previewEffective') }}：</span>
            <el-tag
              data-testid="preview-effective"
              :type="previewDialog.result.effective_enabled ? 'success' : 'info'"
            >
              {{ previewDialog.result.effective_enabled ? t('supplyChain.status.active') : t('supplyChain.status.defaultOff') }}
            </el-tag>
          </p>
          <p>
            <span class="detail-label">{{ t('supplyChain.bindings.account') }}：</span>
            {{ accountLabel(previewDialog.result.channel_account_id || previewDialog.channel_account_id) }}
          </p>
          <p>
            <span class="detail-label">{{ t('supplyChain.bindings.previewAgentStatus') }}：</span>
            {{ statusLabel(previewDialog.result.agent_status) }}
          </p>
          <p>
            <span class="detail-label">{{ t('supplyChain.bindings.previewBindingVersion') }}：</span>
            {{ previewDialog.result.binding_version ?? 0 }}
          </p>
          <p>
            <span class="detail-label">{{ t('supplyChain.bindings.group') }}：</span>
            {{ previewDialog.result.account_group_id || t('supplyChain.common.unset') }}
          </p>
          <p>
            <span class="detail-label">{{ t('supplyChain.bindings.previewGroupVersion') }}：</span>
            {{ previewDialog.result.group_version ?? 0 }}
          </p>
          <div>
            <span class="detail-label">{{ t('supplyChain.bindings.previewMissing') }}：</span>
            <div
              data-testid="preview-missing"
              class="missing-list"
            >
              <template v-if="previewMissing.length">
                <el-tag
                  v-for="missing in previewMissing"
                  :key="missing"
                  type="warning"
                  class="missing-tag"
                >
                  {{ missingLabel(missing) }}
                </el-tag>
              </template>
              <span v-else>{{ t('supplyChain.bindings.previewNoMissing') }}</span>
            </div>
          </div>
        </template>
        <p v-else-if="previewDialog.error">
          {{ previewDialog.error }}
        </p>
      </div>
    </el-dialog>

    <el-dialog
      v-model="agentDeleteDialog.visible"
      :title="t('supplyChain.agents.deleteTitle')"
      width="min(540px, 94vw)"
    >
      <div data-testid="agent-delete-dialog">
        <p>{{ agentDeleteDialog.name }}</p>
        <p class="card-hint">
          {{ t('supplyChain.agents.deleteHint') }}
        </p>
        <el-input
          v-model="agentDeleteDialog.reason"
          data-testid="agent-delete-reason"
          :placeholder="t('supplyChain.common.reasonPlaceholder')"
        />
      </div>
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

    <el-dialog
      v-model="revokeDialog.visible"
      :title="t('supplyChain.scopes.revokeTitle')"
      width="min(540px, 94vw)"
    >
      <div data-testid="scope-revoke-dialog">
        <p>{{ t('supplyChain.scopes.revokeTarget', { id: revokeDialog.id }) }}</p>
        <p data-testid="scope-revoke-version">
          {{ t('supplyChain.scopes.revokeVersion', { version: revokeDialog.version }) }}
        </p>
        <el-form
          label-width="110px"
          @submit.prevent
        >
          <el-form-item
            :label="t('supplyChain.scopes.revokeReason')"
            required
          >
            <el-input
              v-model="revokeDialog.reason"
              data-testid="scope-revoke-reason"
              :placeholder="t('supplyChain.scopes.revokeReasonPlaceholder')"
            />
          </el-form-item>
        </el-form>
      </div>
      <template #footer>
        <el-button @click="revokeDialog.visible = false">
          {{ t('supplyChain.common.cancel') }}
        </el-button>
        <el-button
          type="danger"
          :loading="revokeDialog.saving"
          data-testid="scope-revoke-submit"
          @click="submitScopeRevoke"
        >
          {{ t('supplyChain.scopes.revokeSubmit') }}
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

const { t } = useI18n({ useScope: 'global' })

const loadError = ref('')
const agents = ref([])
const bindings = ref([])
const scopes = ref([])
const accounts = ref([])
const employees = ref([])
const agentsLoading = ref(false)
const bindingsLoading = ref(false)
const scopesLoading = ref(false)
const optionsLoading = ref(false)
const groupsLoading = ref(false)
const groupsError = ref('')
const notificationGroups = ref([])

const agentDialog = reactive({ visible: false, saving: false, name: '', reason: '' })
const agentToggleDialog = reactive({ visible: false, saving: false, agent: null, targetStatus: 'active', reason: '' })
const agentDeleteDialog = reactive({ visible: false, saving: false, id: null, name: '', version: 0, reason: '' })
const bindingDialog = reactive({
  visible: false,
  saving: false,
  mode: 'create',
  channel_account_id: '',
  agent_id: null,
  enabled: false,
  expected_version: 0,
  reason: ''
})
const previewDialog = reactive({ visible: false, loading: false, result: null, error: '', channel_account_id: '' })
const groupForm = reactive({ group_id: '', expected_version: 1, channel_account_ids: [], employee_user_ids: [], reason: '' })
const groupSaving = ref(false)
const savedGroup = ref(null)
const scopeForm = reactive({ group_id: '', group_version: 1, account_ids: [], version: 1, expires_at: null, reason: '' })
const scopeSaving = ref(false)
const revokeDialog = reactive({ visible: false, saving: false, id: '', version: 0, reason: '' })

const accountById = computed(() => new Map(accounts.value.map(account => [String(account.id), account])))
const agentById = computed(() => new Map(agents.value.map(agent => [String(agent.id), agent])))
const boundAccountIDs = computed(() => new Set(bindings.value.map(binding => String(binding.channel_account_id))))
const unboundAccounts = computed(() => accounts.value.filter(account => !boundAccountIDs.value.has(String(account.id))))
const effectiveBindingCount = computed(() => bindings.value.filter(binding => {
  const agent = agentById.value.get(String(binding.agent_id))
  return !!binding.enabled && !!binding.account_group_id && Number(binding.account_group_version) > 0 && agent?.status === 'active'
}).length)
const explicitlyEnabled = computed(() => effectiveBindingCount.value > 0)
const previewMissing = computed(() => Array.isArray(previewDialog.result?.missing) ? previewDialog.result.missing : [])

function normalizeList(payload) {
  if (Array.isArray(payload)) return payload
  if (Array.isArray(payload?.list)) return payload.list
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

function accountLabel(id) {
  if (id === null || id === undefined || id === '') return t('supplyChain.common.unset')
  const account = accountById.value.get(String(id))
  return account?.name ? `${account.name} (#${id})` : `#${id}`
}

function agentLabel(id) {
  const agent = agentById.value.get(String(id))
  return agent?.name || (id ? `#${id}` : t('supplyChain.common.unset'))
}

function employeeOptionLabel(employee) {
  return `${employee.real_name || employee.username || `#${employee.id}`} (#${employee.id})`
}

function employeeListLabel(value) {
  const list = Array.isArray(value) ? value : parseAccountIDs(value)
  if (!list.length) return t('supplyChain.common.unset')
  const byID = new Map(employees.value.map(employee => [String(employee.id), employee]))
  return list.map(id => {
    const employee = byID.get(String(id))
    if (employee) return employeeOptionLabel(employee)
    return `#${id}`
  }).join(', ')
}

function accountOptionLabel(account) {
  return `${account.name || `#${account.id}`} (#${account.id})`
}

function statusLabel(status) {
  if (!status) return t('supplyChain.common.unset')
  const key = `supplyChain.status.${status}`
  const label = t(key)
  return label === key ? status : label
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

function parseAccountIDs(value) {
  if (Array.isArray(value)) return value.map(id => String(id))
  if (typeof value === 'string' && value.trim()) {
    try {
      const parsed = JSON.parse(value)
      if (Array.isArray(parsed)) return parsed.map(id => String(id))
    } catch {
      return value.split(',').map(item => item.trim()).filter(Boolean)
    }
  }
  return []
}

function scopeAccountLabels(value) {
  const ids = parseAccountIDs(value)
  if (!ids.length) return t('supplyChain.common.unset')
  return ids.map(id => accountLabel(id)).join(', ')
}

function formatDateTime(value) {
  if (!value) return t('supplyChain.common.unset')
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return String(value)
  return date.toLocaleString()
}

function missingLabel(code) {
  const known = ['agent', 'agent_active', 'binding_enabled', 'account_notification_group']
  if (known.includes(code)) return t(`supplyChain.bindings.missing.${code}`)
  return t('supplyChain.bindings.missing.unknown', { code })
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
    scopes.value = normalizeList(await supplyChainApi.listSupplyChainMatchScopes())
  } finally {
    scopesLoading.value = false
  }
}

async function loadOptions() {
  optionsLoading.value = true
  try {
    const [accountResult, employeeResult] = await Promise.all([
      channelAccountApi.listAccounts(),
      listSystemUsers({ page: 1, size: 200 })
    ])
    accounts.value = normalizeList(accountResult)
    employees.value = normalizeList(employeeResult)
  } finally {
    optionsLoading.value = false
  }
}

async function loadNotificationGroups() {
  groupsLoading.value = true
  groupsError.value = ''
  try {
    if (typeof supplyChainApi.listSupplyChainNotificationGroups !== 'function') {
      throw new Error(t('supplyChain.group.listError'))
    }
    notificationGroups.value = normalizeList(await supplyChainApi.listSupplyChainNotificationGroups())
  } catch (error) {
    notificationGroups.value = []
    groupsError.value = resolveErrorText(error, 'supplyChain.group.listError')
  } finally {
    groupsLoading.value = false
  }
}

function openAgentDelete(row) {
  Object.assign(agentDeleteDialog, {
    visible: true,
    saving: false,
    id: row.id,
    name: row.name || `#${row.id}`,
    version: Number(row.version || 0),
    reason: ''
  })
}

async function submitAgentDelete() {
  const reason = agentDeleteDialog.reason.trim()
  if (!reason) {
    ElMessage.warning(t('supplyChain.agents.validationReason'))
    return
  }
  agentDeleteDialog.saving = true
  try {
    if (typeof supplyChainApi.deleteSupplyChainAgent !== 'function') {
      throw new Error(t('supplyChain.errors.operationFailed'))
    }
    await supplyChainApi.deleteSupplyChainAgent({
      agent_id: agentDeleteDialog.id,
      expected_version: agentDeleteDialog.version,
      reason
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

async function loadAll() {
  loadError.value = ''
  const results = await Promise.allSettled([loadAgents(), loadBindings(), loadScopes(), loadOptions()])
  const failure = results.find(result => result.status === 'rejected')
  if (failure) loadError.value = resolveErrorText(failure.reason, 'supplyChain.errors.loadFailed')
}

function openAgentCreate() {
  agentDialog.name = ''
  agentDialog.reason = ''
  agentDialog.visible = true
}

async function submitAgentCreate() {
  const name = agentDialog.name.trim()
  const reason = agentDialog.reason.trim()
  if (!name) {
    ElMessage.warning(t('supplyChain.agents.validationName'))
    return
  }
  if (!reason) {
    ElMessage.warning(t('supplyChain.agents.validationReason'))
    return
  }
  agentDialog.saving = true
  try {
    await supplyChainApi.createSupplyChainAgent({ name, reason })
    ElMessage.success(t('supplyChain.agents.createSuccess'))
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
  agentToggleDialog.reason = ''
  agentToggleDialog.visible = true
}

async function submitAgentToggle() {
  const row = agentToggleDialog.agent
  if (!row) return
  const reason = agentToggleDialog.reason.trim()
  if (!reason) {
    ElMessage.warning(t('supplyChain.agents.validationReason'))
    return
  }
  agentToggleDialog.saving = true
  try {
    await supplyChainApi.updateSupplyChainAgent({
      agent_id: row.id,
      name: row.name,
      status: agentToggleDialog.targetStatus,
      expected_version: Number(row.version),
      reason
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

function openBindingCreate() {
  Object.assign(bindingDialog, {
    visible: true,
    saving: false,
    mode: 'create',
    channel_account_id: '',
    agent_id: null,
    enabled: false,
    expected_version: 0,
    reason: ''
  })
}

function openBindingEdit(row) {
  Object.assign(bindingDialog, {
    visible: true,
    saving: false,
    mode: 'edit',
    channel_account_id: String(row.channel_account_id),
    agent_id: Number(row.agent_id),
    enabled: !!row.enabled,
    expected_version: Number(row.version || 0),
    reason: ''
  })
}

async function submitBinding() {
  if (bindingDialog.mode === 'create' && !bindingDialog.channel_account_id) {
    ElMessage.warning(t('supplyChain.bindings.validationAccount'))
    return
  }
  if (bindingDialog.agent_id === null || bindingDialog.agent_id === '') {
    ElMessage.warning(t('supplyChain.bindings.validationAgent'))
    return
  }
  const expectedVersion = bindingDialog.mode === 'create' ? 0 : Number(bindingDialog.expected_version)
  if (bindingDialog.mode === 'edit' && !(expectedVersion > 0)) {
    ElMessage.warning(t('supplyChain.bindings.validationVersion'))
    return
  }
  const reason = bindingDialog.reason.trim()
  if (!reason) {
    ElMessage.warning(t('supplyChain.bindings.validationReason'))
    return
  }
  bindingDialog.saving = true
  try {
    await supplyChainApi.updateSupplyChainBinding({
      channel_account_id: String(bindingDialog.channel_account_id),
      agent_id: Number(bindingDialog.agent_id),
      enabled: bindingDialog.mode === 'create' ? false : !!bindingDialog.enabled,
      expected_version: expectedVersion,
      reason
    })
    ElMessage.success(t('supplyChain.bindings.saveSuccess'))
    bindingDialog.visible = false
    await loadBindings().catch(() => {})
  } catch (error) {
    ElMessage.error(resolveErrorText(error, 'supplyChain.errors.operationFailed'))
  } finally {
    bindingDialog.saving = false
  }
}

async function openBindingPreview(row) {
  Object.assign(previewDialog, {
    visible: true,
    loading: true,
    result: null,
    error: '',
    channel_account_id: String(row.channel_account_id)
  })
  try {
    previewDialog.result = await supplyChainApi.previewSupplyChainBinding(String(row.channel_account_id))
  } catch (error) {
    previewDialog.error = resolveErrorText(error, 'supplyChain.bindings.previewFailed')
    ElMessage.error(previewDialog.error)
  } finally {
    previewDialog.loading = false
  }
}

function openGroupFromBinding(row) {
  groupForm.group_id = row.account_group_id || ''
  groupForm.expected_version = Number(row.account_group_version) > 0 ? Number(row.account_group_version) : 1
  groupForm.channel_account_ids = [String(row.channel_account_id)]
}

async function submitGroup() {
  const accountIDs = (groupForm.channel_account_ids || []).map(id => String(id).trim()).filter(Boolean)
  const employeeIDs = (groupForm.employee_user_ids || [])
    .map(id => Number(id))
    .filter(id => Number.isFinite(id) && id > 0)
  const expectedVersion = Number(groupForm.expected_version)
  const reason = groupForm.reason.trim()
  if (!accountIDs.length) {
    ElMessage.warning(t('supplyChain.group.validationAccounts'))
    return
  }
  if (!employeeIDs.length) {
    ElMessage.warning(t('supplyChain.group.validationEmployees'))
    return
  }
  if (!(expectedVersion > 0)) {
    ElMessage.warning(t('supplyChain.group.validationVersion'))
    return
  }
  if (!reason) {
    ElMessage.warning(t('supplyChain.group.validationReason'))
    return
  }
  const payload = {
    channel_account_ids: accountIDs,
    expected_version: expectedVersion,
    employee_user_ids: employeeIDs,
    reason
  }
  const groupID = groupForm.group_id.trim()
  if (groupID) payload.group_id = groupID
  groupSaving.value = true
  try {
    const saved = await supplyChainApi.replaceSupplyChainAccountNotificationGroupMembers(payload)
    savedGroup.value = saved || { group_id: groupID, version: expectedVersion }
    if (saved?.group_id) groupForm.group_id = saved.group_id
    if (saved?.version) groupForm.expected_version = Number(saved.version)
    ElMessage.success(t('supplyChain.group.saveSuccess'))
    await loadBindings().catch(() => {})
  } catch (error) {
    ElMessage.error(resolveErrorText(error, 'supplyChain.errors.operationFailed'))
  } finally {
    groupSaving.value = false
  }
}

async function submitScopeGrant() {
  const groupID = scopeForm.group_id.trim()
  const groupVersion = Number(scopeForm.group_version)
  const accountIDs = (scopeForm.account_ids || []).map(id => String(id).trim()).filter(Boolean)
  const version = Number(scopeForm.version)
  const reason = scopeForm.reason.trim()
  if (!groupID) {
    ElMessage.warning(t('supplyChain.scopes.validationGroup'))
    return
  }
  if (!(groupVersion > 0)) {
    ElMessage.warning(t('supplyChain.scopes.validationGroupVersion'))
    return
  }
  if (!accountIDs.length) {
    ElMessage.warning(t('supplyChain.scopes.validationAccounts'))
    return
  }
  if (!(version > 0)) {
    ElMessage.warning(t('supplyChain.scopes.validationVersion'))
    return
  }
  if (!reason) {
    ElMessage.warning(t('supplyChain.scopes.validationReason'))
    return
  }
  const payload = {
    group_id: groupID,
    group_version: groupVersion,
    account_ids: accountIDs,
    version,
    reason
  }
  if (scopeForm.expires_at) {
    const expiresAt = scopeForm.expires_at instanceof Date ? scopeForm.expires_at : new Date(scopeForm.expires_at)
    if (!Number.isNaN(expiresAt.getTime())) payload.expires_at = expiresAt.toISOString()
  }
  scopeSaving.value = true
  try {
    await supplyChainApi.grantSupplyChainMatchScope(payload)
    ElMessage.success(t('supplyChain.scopes.grantSuccess'))
    scopeForm.reason = ''
    scopeForm.expires_at = null
    await loadScopes().catch(() => {})
  } catch (error) {
    ElMessage.error(resolveErrorText(error, 'supplyChain.errors.operationFailed'))
  } finally {
    scopeSaving.value = false
  }
}

function openScopeRevoke(row) {
  Object.assign(revokeDialog, {
    visible: true,
    saving: false,
    id: row.id,
    version: Number(row.version),
    reason: ''
  })
}

async function submitScopeRevoke() {
  const reason = revokeDialog.reason.trim()
  if (!reason) {
    ElMessage.warning(t('supplyChain.scopes.validationRevokeReason'))
    return
  }
  if (!revokeDialog.id || !(Number(revokeDialog.version) > 0)) {
    ElMessage.warning(t('supplyChain.scopes.validationVersion'))
    return
  }
  revokeDialog.saving = true
  try {
    await supplyChainApi.revokeSupplyChainMatchScope(revokeDialog.id, {
      reason,
      version: Number(revokeDialog.version)
    })
    ElMessage.success(t('supplyChain.scopes.revokeSuccess'))
    revokeDialog.visible = false
    await loadScopes().catch(() => {})
  } catch (error) {
    ElMessage.error(resolveErrorText(error, 'supplyChain.errors.operationFailed'))
  } finally {
    revokeDialog.saving = false
  }
}

onMounted(loadAll)
</script>

<style scoped>
.supply-chain-config-page {
  padding: 16px;
}

.page-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 16px;
}

.page-title {
  margin: 0 0 6px;
  font-size: 20px;
}

.page-sub {
  margin: 0;
  color: #606266;
  font-size: 13px;
  line-height: 1.6;
}

.status-tags {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 8px;
  flex-shrink: 0;
}

.section-gap {
  margin-bottom: 16px;
}

.section-top-gap {
  margin-top: 16px;
}

.card-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
}

.card-title {
  display: block;
  font-size: 15px;
  font-weight: 600;
  color: #303133;
}

.card-hint {
  display: block;
  margin-top: 4px;
  color: #909399;
  font-size: 12px;
  line-height: 1.5;
}

.form-title {
  margin-bottom: 12px;
  font-size: 14px;
  font-weight: 600;
  color: #303133;
}

.form-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
}

.field-hint {
  margin-left: 12px;
}

.detail-label {
  color: #606266;
}

.missing-list {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 8px;
  min-height: 24px;
}

.missing-tag {
  margin: 0;
}
</style>
