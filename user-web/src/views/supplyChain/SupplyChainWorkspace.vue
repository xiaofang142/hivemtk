<template>
  <div
    class="supply-chain-workspace-page"
    :class="{ 'is-embedded': isEmbedded }"
  >
    <div
      v-if="!isEmbedded"
      class="page-head"
    >
      <div>
        <h2 class="page-title">
          {{ t('supplyChain.workspace.title') }}
        </h2>
        <p class="page-sub">
          {{ t('supplyChain.workspace.subtitle') }}
        </p>
      </div>
      <div class="mode-switch">
        <el-button
          v-for="mode in visibleModes"
          :key="mode"
          :type="activeMode === mode ? 'primary' : 'default'"
          :data-testid="`mode-${mode}`"
          @click="switchMode(mode)"
        >
          {{ t(`supplyChain.workspace.modes.${mode}`) }}
        </el-button>
        <el-button
          :type="assistant.open ? 'primary' : 'default'"
          data-testid="assistant-toggle"
          @click="toggleAssistant"
        >
          {{ t('supplyChain.workspace.assistant.button') }}
        </el-button>
      </div>
    </div>

    <el-card
      v-if="!isEmbedded && assistant.open"
      class="section-gap assistant-panel"
      shadow="never"
      data-testid="assistant-panel"
    >
      <template #header>
        <div class="card-head">
          <div>
            <span class="card-title">{{ t('supplyChain.workspace.assistant.title') }}</span>
            <span class="card-hint">{{ t('supplyChain.workspace.assistant.hint') }}</span>
          </div>
        </div>
      </template>
      <div class="filter-row">
        <el-input
          v-model="assistant.question"
          data-testid="assistant-question"
          :placeholder="t('supplyChain.workspace.assistant.questionPlaceholder')"
          clearable
          style="flex: 1; min-width: 260px"
          @keyup.enter="askAssistant"
        />
        <el-button
          type="primary"
          :loading="assistant.loading"
          :disabled="!assistant.question.trim()"
          data-testid="assistant-ask"
          @click="askAssistant"
        >
          {{ t('supplyChain.workspace.assistant.ask') }}
        </el-button>
      </div>
      <el-alert
        v-if="assistant.error"
        data-testid="assistant-error"
        :title="assistant.error"
        type="error"
        :closable="false"
        show-icon
        class="section-gap"
      />
      <div
        v-if="assistant.status"
        class="assistant-result"
        data-testid="assistant-answer"
      >
        <div class="assistant-result-head">
          <el-tag
            :type="assistantStatusTagType(assistant.status)"
            size="small"
            effect="light"
            data-testid="assistant-status"
          >
            {{ assistantStatusText(assistant.status) }}
          </el-tag>
          <span
            v-if="assistant.evidence.length"
            class="muted"
            data-testid="assistant-cited-summary"
          >
            {{ t('supplyChain.workspace.assistant.citedSummary', { cited: assistantCitedCount, total: assistant.evidence.length }) }}
          </span>
        </div>
        <div
          v-if="assistantAnswerLines.length"
          class="assistant-answer-body"
          data-testid="assistant-answer-text"
        >
          <template
            v-for="(line, index) in assistantAnswerLines"
            :key="`answer-${index}`"
          >
            <div
              v-if="line.list"
              class="assistant-answer-line is-list"
            >
              <span class="assistant-answer-bullet">•</span>
              <span>{{ line.text }}</span>
            </div>
            <p
              v-else
              class="assistant-answer-line"
            >
              {{ line.text }}
            </p>
          </template>
        </div>
        <div
          v-else-if="assistant.status === 'degraded_no_evidence'"
          class="muted assistant-empty-hint"
          data-testid="assistant-empty-hint"
        >
          {{ t('supplyChain.workspace.assistant.noEvidenceHint') }}
        </div>
      </div>
      <div
        v-if="assistantEvidenceCards.length"
        class="assistant-evidence-section"
        data-testid="assistant-evidence"
      >
        <div class="assistant-section-head">
          <span class="detail-label">
            {{ t('supplyChain.workspace.assistant.evidence') }} ({{ assistantEvidenceCards.length }})
          </span>
          <span class="muted">{{ t('supplyChain.workspace.assistant.evidenceHint') }}</span>
        </div>
        <div class="assistant-evidence-grid">
          <article
            v-for="entry in assistantEvidenceCards"
            :key="entry.ref || `evidence-${entry.index}`"
            class="assistant-evidence-card"
            :class="{ 'is-cited': entry.cited }"
            :data-testid="`assistant-evidence-card-${entry.index}`"
          >
            <div class="assistant-evidence-card-head">
              <div class="assistant-tags">
                <el-tag
                  size="small"
                  effect="plain"
                >
                  {{ assistantSourceLabel(entry.source) }}
                </el-tag>
                <el-tag
                  v-if="assistantRoleLabel(entry.role)"
                  size="small"
                  :type="entry.role === 'buyer' ? 'primary' : 'success'"
                  effect="light"
                >
                  {{ assistantRoleLabel(entry.role) }}
                </el-tag>
                <el-tag
                  v-if="entry.cited"
                  size="small"
                  type="warning"
                  effect="light"
                  data-testid="assistant-evidence-cited"
                >
                  {{ t('supplyChain.workspace.assistant.cited') }}
                </el-tag>
              </div>
              <span class="muted">{{ assistantPermissionLabel(entry.permission_status) }}</span>
            </div>
            <template v-if="hasStructuredAssistantEvidence(entry)">
              <div
                v-if="entry.title"
                class="assistant-evidence-title"
              >
                {{ entry.title }}
              </div>
              <div
                v-if="entry.customer_name"
                class="assistant-evidence-customer"
              >
                <span class="muted">{{ t('supplyChain.workspace.common.customerName') }}：</span>
                <span>{{ readableCustomerName(entry.customer_name, '') }}</span>
              </div>
              <dl
                v-if="assistantSpecification(entry) || entry.price || entry.item_state || entry.knowledge_field"
                class="assistant-fields"
              >
                <div
                  v-if="assistantSpecification(entry)"
                  class="assistant-field is-wide"
                >
                  <dt>{{ t('supplyChain.workspace.common.specification') }}</dt>
                  <dd>{{ assistantSpecification(entry) }}</dd>
                </div>
                <div
                  v-if="entry.price"
                  class="assistant-field"
                >
                  <dt>{{ t('supplyChain.workspace.common.price') }}</dt>
                  <dd>{{ entry.price }}</dd>
                </div>
                <div
                  v-if="entry.item_state"
                  class="assistant-field"
                >
                  <dt>{{ t('supplyChain.workspace.common.status') }}</dt>
                  <dd>{{ entry.item_state }}</dd>
                </div>
                <div
                  v-if="entry.knowledge_field"
                  class="assistant-field is-wide"
                >
                  <dt>{{ t('supplyChain.workspace.assistant.knowledgeField') }}</dt>
                  <dd>{{ entry.knowledge_field }}</dd>
                </div>
                <div
                  v-if="entry.knowledge_field || entry.knowledge_value"
                  class="assistant-field is-wide"
                >
                  <dt>{{ t('supplyChain.workspace.assistant.knowledgeValue') }}</dt>
                  <dd>{{ entry.knowledge_value || t('supplyChain.workspace.common.unset') }}</dd>
                </div>
              </dl>
              <div
                v-if="entry.kind === 'match' && (entry.counterpart_title || entry.counterpart_customer_name || entry.counterpart_specification || entry.counterpart_price)"
                class="assistant-counterpart"
              >
                <div class="assistant-counterpart-title">
                  {{ t('supplyChain.workspace.common.counterpart') }}
                </div>
                <div
                  v-if="entry.counterpart_title"
                  class="assistant-counterpart-name"
                >
                  {{ entry.counterpart_title }}
                </div>
                <div
                  v-if="entry.counterpart_customer_name"
                  class="assistant-evidence-customer"
                >
                  <span class="muted">{{ t('supplyChain.workspace.common.customerName') }}：</span>
                  <span>{{ readableCustomerName(entry.counterpart_customer_name, '') }}</span>
                </div>
                <dl
                  v-if="assistantCounterpartSpecification(entry) || entry.counterpart_price"
                  class="assistant-fields"
                >
                  <div
                    v-if="assistantCounterpartSpecification(entry)"
                    class="assistant-field is-wide"
                  >
                    <dt>{{ t('supplyChain.workspace.common.specification') }}</dt>
                    <dd>{{ assistantCounterpartSpecification(entry) }}</dd>
                  </div>
                  <div
                    v-if="entry.counterpart_price"
                    class="assistant-field"
                  >
                    <dt>{{ t('supplyChain.workspace.common.price') }}</dt>
                    <dd>{{ entry.counterpart_price }}</dd>
                  </div>
                </dl>
              </div>
              <div
                v-if="entry.excerpt"
                class="assistant-excerpt"
              >
                <div class="assistant-section-label">
                  {{ t('supplyChain.workspace.common.excerpt') }}
                </div>
                <CollapsibleText
                  :text="entry.excerpt"
                  :max-length="160"
                />
              </div>
              <div
                v-if="entry.kind === 'source' && (entry.author_name || entry.account_name || readableEvidenceTime(entry.occurred_at))"
                class="assistant-source-meta muted"
              >
                <span v-if="entry.author_name">{{ t('supplyChain.workspace.common.author') }}：{{ entry.author_name }}</span>
                <span v-if="entry.account_name">{{ t('supplyChain.workspace.common.account') }}：{{ entry.account_name }}</span>
                <span v-if="readableEvidenceTime(entry.occurred_at)">{{ t('supplyChain.workspace.common.sourceTime') }}：{{ readableEvidenceTime(entry.occurred_at) }}</span>
              </div>
            </template>
            <CollapsibleText
              v-if="assistantEvidenceShowsSnippet(entry)"
              :text="entry.snippet || t('supplyChain.workspace.common.unset')"
              :max-length="160"
            />
            <div
              v-if="entry.customer_id || (entry.session_id && entry.message_id)"
              class="assistant-evidence-actions"
            >
              <el-button
                v-if="entry.customer_id"
                link
                type="primary"
                size="small"
                :data-testid="`assistant-evidence-customer-${entry.index}`"
                @click="navigateCustomer(entry.customer_id, assistantEvidenceNavigation(entry))"
              >
                {{ t('supplyChain.workspace.common.customer360') }}
              </el-button>
              <el-button
                v-if="entry.session_id && entry.message_id"
                link
                type="primary"
                size="small"
                :data-testid="`assistant-evidence-message-${entry.index}`"
                @click="navigateAssistantMessage(entry)"
              >
                {{ t('supplyChain.workspace.common.viewMessage') }}
              </el-button>
            </div>
          </article>
        </div>
      </div>
    </el-card>

    <el-alert
      v-if="loadError"
      data-testid="workspace-load-error"
      :title="loadError"
      type="error"
      :closable="false"
      show-icon
      class="section-gap"
    />

    <el-card
      v-if="activeMode === 'library'"
      class="section-gap"
      shadow="never"
      data-testid="workspace-library"
    >
      <template #header>
        <div class="card-head">
          <div>
            <span class="card-title">{{ t('supplyChain.workspace.library.title') }}</span>
            <span class="card-hint">{{ t('supplyChain.workspace.library.hint') }}</span>
          </div>
        </div>
      </template>
      <div class="filter-row">
        <el-radio-group
          v-model="libraryRole"
          data-testid="library-role"
          @change="loadLibrary"
        >
          <el-radio-button
            value="buyer"
            data-testid="library-role-buyer"
          >
            {{ t('supplyChain.workspace.roles.buyer') }}
          </el-radio-button>
          <el-radio-button
            value="seller"
            data-testid="library-role-seller"
          >
            {{ t('supplyChain.workspace.roles.seller') }}
          </el-radio-button>
        </el-radio-group>
        <el-select
          v-model="libraryFilter.status"
          data-testid="library-status"
          :placeholder="t('supplyChain.workspace.library.statusFilter')"
          style="width: 180px"
          @change="applyLibraryFilter"
        >
          <el-option
            :label="t('supplyChain.workspace.status.all')"
            value=""
          />
          <el-option
            v-for="status in itemStatuses"
            :key="status"
            :label="statusLabel(status)"
            :value="status"
          />
        </el-select>
        <el-input
          v-model="libraryFilter.keyword"
          data-testid="library-keyword"
          :placeholder="t('supplyChain.workspace.library.keywordPlaceholder')"
          clearable
          style="width: 240px"
          @keyup.enter="applyLibraryFilter"
        />
        <el-checkbox
          v-model="libraryFilter.includeHistorical"
          data-testid="library-history"
          @change="applyLibraryFilter"
        >
          {{ t('supplyChain.workspace.common.historical') }}
        </el-checkbox>
        <el-button
          :loading="libraryLoading"
          data-testid="library-refresh"
          @click="loadLibrary"
        >
          {{ t('supplyChain.workspace.library.refresh') }}
        </el-button>
      </div>
      <el-alert
        v-if="libraryError"
        data-testid="library-error"
        :title="libraryError"
        type="error"
        :closable="false"
        show-icon
        class="section-gap"
      />
      <div
        v-if="!libraryError"
        class="list-summary"
        data-testid="library-summary"
      >
        <span>{{ libraryRole === 'buyer' ? t('supplyChain.workspace.library.buyerTitle') : t('supplyChain.workspace.library.sellerTitle') }}</span>
        <span data-testid="library-totals">
          {{ libraryRole === 'buyer'
            ? t('supplyChain.workspace.common.buyerCount', { customers: libraryPage.total_customers, items: libraryPage.total_items })
            : t('supplyChain.workspace.common.sellerCount', { customers: libraryPage.total_customers, items: libraryPage.total_items }) }}
        </span>
        <span v-if="libraryFilter.status === 'active'">{{ t('supplyChain.workspace.library.defaultActiveHint') }}</span>
      </div>
      <el-table
        v-if="!libraryError"
        v-loading="libraryLoading"
        :data="libraryItems"
        border
        stripe
        :empty-text="libraryLoading ? t('supplyChain.workspace.common.loading') : t('supplyChain.workspace.library.empty')"
        data-testid="library-table"
      >
        <el-table-column
          :label="t('supplyChain.workspace.common.customerName')"
          min-width="140"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              @click="navigateCustomer(row.customer_id)"
            >
              {{ customerNameLabel(row.customer_name) }}
            </el-button>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('supplyChain.workspace.common.role')"
          width="110"
        >
          <template #default="{ row }">
            {{ roleLabel(row.role || libraryRole) }}
          </template>
        </el-table-column>
        <el-table-column
          prop="title"
          :label="t('supplyChain.workspace.common.title')"
          min-width="150"
          show-overflow-tooltip
        />
        <el-table-column
          :label="t('supplyChain.workspace.common.specification')"
          min-width="140"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            {{ readableSpecification(row.specification) || t('supplyChain.workspace.common.unset') }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('supplyChain.workspace.common.price')"
          min-width="110"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            {{ priceText(row) || t('supplyChain.workspace.common.unset') }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('supplyChain.workspace.common.status')"
          width="120"
        >
          <template #default="{ row }">
            <el-tag
              v-if="row.status"
              size="small"
              :type="row.status === 'active' ? 'success' : 'info'"
            >
              {{ statusLabel(row.status) }}
            </el-tag>
            <el-tag
              size="small"
              :type="row.historical ? 'info' : 'success'"
            >
              {{ row.historical ? t('supplyChain.workspace.common.historicalYes') : t('supplyChain.workspace.common.historicalNo') }}
            </el-tag>
            <el-tag
              v-if="row.source_restricted"
              size="small"
              type="warning"
            >
              {{ t('supplyChain.workspace.common.sourceRestricted') }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('supplyChain.workspace.common.sourceAccount')"
          min-width="120"
        >
          <template #default="{ row }">
            {{ sourceAccountLabel(row.source_account_id, row.source_account_name) }}
          </template>
        </el-table-column>
        <el-table-column
          :label="t('supplyChain.workspace.common.evidence')"
          min-width="240"
        >
          <template #default="{ row }">
            <div class="collapsible-cell">
              <el-button
                link
                type="primary"
                data-testid="library-evidence-toggle"
                :aria-expanded="isLibraryEvidenceExpanded(row)"
                @click="toggleLibraryEvidence(row)"
              >
                {{ t('supplyChain.workspace.common.evidence') }} ({{ (row.evidence || []).length }})
                {{ isLibraryEvidenceExpanded(row) ? t('supplyChain.workspace.common.collapse') : t('supplyChain.workspace.common.expand') }}
              </el-button>
              <div
                v-if="!isLibraryEvidenceExpanded(row)"
                class="muted"
                data-testid="library-evidence-preview"
              >
                {{ (row.evidence || []).length ? evidenceSummary(row.evidence[0], row.customer_name) : t('supplyChain.workspace.common.noEvidence') }}
              </div>
              <div
                v-else-if="!(row.evidence || []).length"
                class="muted"
              >
                {{ t('supplyChain.workspace.common.noEvidence') }}
              </div>
              <div
                v-for="(evidence, index) in isLibraryEvidenceExpanded(row) ? (row.evidence || []) : []"
                :key="index"
                class="evidence-line"
                data-testid="library-evidence-entry"
              >
                <CollapsibleText :text="evidence.excerpt || t('supplyChain.workspace.common.unset')" />
                <span class="muted">
                  {{ t('supplyChain.workspace.common.author') }}: {{ evidenceAuthorLabel(evidence, row.customer_name) }} ·
                  {{ t('supplyChain.workspace.common.sourceAccount') }}: {{ sourceAccountLabel(evidence.source_account_id, evidence.source_account_name) }} ·
                  {{ t('supplyChain.workspace.common.sourceTime') }}: {{ evidenceTimeLabel(evidence) }}
                </span>
                <div class="evidence-actions">
                  <el-button
                    link
                    type="primary"
                    data-testid="library-evidence-source"
                    @click="navigateEvidence(row.customer_id, evidence, 'sourceHistory')"
                  >
                    {{ t('supplyChain.workspace.common.viewSource') }}
                  </el-button>
                  <el-button
                    link
                    type="primary"
                    data-testid="library-evidence-message"
                    @click="navigateEvidence(row.customer_id, evidence, 'messageHub')"
                  >
                    {{ t('supplyChain.workspace.common.viewMessage') }}
                  </el-button>
                </div>
              </div>
            </div>
          </template>
        </el-table-column>
        <el-table-column
          :label="t('supplyChain.workspace.common.matches')"
          min-width="240"
        >
          <template #default="{ row }">
            <div class="collapsible-cell">
              <el-button
                link
                type="primary"
                data-testid="library-matches-toggle"
                :aria-expanded="isLibraryMatchesExpanded(row)"
                @click="toggleLibraryMatches(row)"
              >
                {{ t('supplyChain.workspace.common.visibleMatchCount', { count: row.visible_match_count ?? (row.matches || []).length }) }}
                {{ isLibraryMatchesExpanded(row) ? t('supplyChain.workspace.common.collapse') : t('supplyChain.workspace.common.expand') }}
              </el-button>
              <div
                v-if="!isLibraryMatchesExpanded(row)"
                class="muted"
                data-testid="library-matches-preview"
              >
                {{ (row.matches || []).length
                  ? `${customerNameLabel(row.matches[0]?.counterpart?.customer_name)} · ${row.matches[0]?.counterpart?.title || t('supplyChain.workspace.common.unset')}`
                  : t('supplyChain.workspace.common.noMatches') }}
              </div>
              <div
                v-else-if="!(row.matches || []).length"
                class="muted"
              >
                {{ t('supplyChain.workspace.common.noMatches') }}
              </div>
              <div
                v-for="match in isLibraryMatchesExpanded(row) ? (row.matches || []) : []"
                :key="match.pair_id"
                class="library-match-card"
                data-testid="library-match-detail"
              >
                <div
                  v-for="side in libraryMatchSideList(row, match)"
                  :key="side.role"
                  class="match-party"
                  :data-testid="`library-match-${side.role}`"
                >
                  <div class="match-party-head">
                    <el-tag size="small">
                      {{ roleLabel(side.role) }}
                    </el-tag>
                    <el-button
                      link
                      type="primary"
                      data-testid="library-match-counterpart"
                      @click="navigateCustomer(side.customer_id)"
                    >
                      {{ customerNameLabel(side.customer_name) }}
                    </el-button>
                    <span>{{ side.title || t('supplyChain.workspace.common.unset') }}</span>
                    <span class="muted">
                      {{ t('supplyChain.workspace.common.sourceAccount') }}: {{ sourceAccountLabel(side.source_account_id, side.source_account_name) }} ·
                      {{ readableSpecification(side.specification) || t('supplyChain.workspace.common.unset') }} /
                      {{ priceText(side) || t('supplyChain.workspace.common.unset') }}
                    </span>
                  </div>
                  <div
                    v-if="!(side.evidence || []).length"
                    class="muted"
                  >
                    {{ t('supplyChain.workspace.common.noEvidence') }}
                  </div>
                  <div
                    v-for="(evidence, evidenceIndex) in side.evidence || []"
                    :key="evidenceIndex"
                    class="evidence-line"
                    data-testid="library-match-evidence"
                  >
                    <CollapsibleText :text="evidence.excerpt || t('supplyChain.workspace.common.unset')" />
                    <span class="muted">
                      {{ t('supplyChain.workspace.common.author') }}: {{ evidenceAuthorLabel(evidence, side.customer_name) }} ·
                      {{ t('supplyChain.workspace.common.sourceAccount') }}: {{ sourceAccountLabel(evidence.source_account_id, evidence.source_account_name) }} ·
                      {{ t('supplyChain.workspace.common.sourceTime') }}: {{ evidenceTimeLabel(evidence) }}
                    </span>
                    <el-button
                      link
                      type="primary"
                      class="session-link"
                      data-testid="library-match-session"
                      @click="navigateSideConversation(side.customer_id, evidence)"
                    >
                      {{ sideSessionLabel(side) }}: {{ evidenceSessionLabel(evidence, side.customer_name) }}
                    </el-button>
                    <div class="evidence-actions">
                      <el-button
                        link
                        type="primary"
                        data-testid="library-match-source"
                        @click="navigateEvidence(side.customer_id, evidence, 'sourceHistory')"
                      >
                        {{ t('supplyChain.workspace.common.viewSource') }}
                      </el-button>
                      <el-button
                        link
                        type="primary"
                        data-testid="library-match-message"
                        @click="navigateEvidence(side.customer_id, evidence, 'messageHub')"
                      >
                        {{ t('supplyChain.workspace.common.viewMessage') }}
                      </el-button>
                    </div>
                  </div>
                </div>
              </div>
            </div>
          </template>
        </el-table-column>
      </el-table>
      <div class="pager-row">
        <el-button
          data-testid="library-prev"
          :disabled="libraryFilter.page <= 1"
          @click="changeLibraryPage(-1)"
        >
          {{ t('supplyChain.workspace.common.prev') }}
        </el-button>
        <span data-testid="library-page">{{ t('supplyChain.workspace.common.page', { page: libraryFilter.page }) }}</span>
        <el-button
          data-testid="library-next"
          :disabled="!libraryPage.has_more"
          @click="changeLibraryPage(1)"
        >
          {{ t('supplyChain.workspace.common.next') }}
        </el-button>
      </div>
    </el-card>

    <el-card
      v-if="activeMode === 'customer360'"
      v-loading="c360.loading"
      class="section-gap"
      shadow="never"
      data-testid="workspace-customer360"
    >
      <template #header>
        <div class="card-head">
          <div>
            <span class="card-title">{{ t('supplyChain.workspace.customer360.title') }}</span>
            <span class="card-hint">{{ t('supplyChain.workspace.customer360.hint') }}</span>
          </div>
        </div>
      </template>
      <div class="filter-row">
        <el-input
          v-model="c360.customerId"
          data-testid="customer360-customer-id"
          :placeholder="t('supplyChain.workspace.customer360.customerIdPlaceholder')"
          clearable
          style="width: 260px"
        />
        <el-checkbox
          v-model="c360.includeHistorical"
          data-testid="customer360-history"
          @change="reloadCustomer360"
        >
          {{ t('supplyChain.workspace.search.includeHistorical') }}
        </el-checkbox>
        <el-button
          type="primary"
          :loading="c360.loading"
          data-testid="customer360-load"
          @click="reloadCustomer360"
        >
          {{ t('supplyChain.workspace.customer360.load') }}
        </el-button>
      </div>
      <el-alert
        v-if="c360.error"
        data-testid="customer360-error"
        :title="c360.error"
        type="error"
        :closable="false"
        show-icon
        class="section-gap"
      />
      <el-alert
        v-else-if="c360Restricted"
        data-testid="customer360-restricted"
        :title="t('supplyChain.workspace.customer360.restrictedTitle')"
        :description="t('supplyChain.workspace.customer360.restrictedDescription')"
        type="warning"
        :closable="false"
        show-icon
        class="section-gap"
      />
      <template v-else-if="c360.loaded">
        <el-alert
          v-if="c360.data.status === 'failed'"
          data-testid="customer360-failed"
          :title="t('supplyChain.workspace.customer360.failedTitle')"
          type="error"
          :closable="false"
          show-icon
          class="section-gap"
        />
        <el-alert
          v-else-if="c360.data.status === 'processing'"
          data-testid="customer360-processing"
          :title="t('supplyChain.workspace.customer360.processingTitle')"
          :description="t('supplyChain.workspace.customer360.processingDescription')"
          type="info"
          :closable="false"
          show-icon
          class="section-gap"
        />
        <template v-else>
          <el-alert
            v-if="c360.data.status === 'no_visible_match'"
            data-testid="customer360-no-match"
            :title="t('supplyChain.workspace.customer360.noMatchTitle')"
            type="info"
            :closable="false"
            show-icon
            class="section-gap"
          />
          <div class="dual-lists">
            <el-card
              shadow="never"
              class="role-list"
              data-testid="customer360-buyer"
            >
              <template #header>
                <div class="list-header">
                  <span>{{ t('supplyChain.workspace.customer360.buyerList') }}</span>
                  <span data-testid="customer360-buyer-count">
                    {{ t('supplyChain.workspace.common.buyerCount', { customers: c360.data.buyer.total_customers, items: c360.data.buyer.total_items }) }}
                  </span>
                </div>
              </template>
              <div
                v-if="!c360.data.buyer.items.length"
                class="empty-text"
                data-testid="customer360-buyer-empty"
              >
                {{ t('supplyChain.workspace.customer360.empty') }}
              </div>
              <div
                v-for="item in c360.data.buyer.items"
                :key="item.item_id"
                class="item-card"
                data-testid="customer360-buyer-item"
              >
                <div class="item-head">
                  <strong>{{ item.title }}</strong>
                  <el-tag
                    v-if="item.historical"
                    size="small"
                    type="info"
                  >
                    {{ t('supplyChain.workspace.common.historicalYes') }}
                  </el-tag>
                  <el-tag
                    v-if="item.source_restricted"
                    size="small"
                    type="warning"
                  >
                    {{ t('supplyChain.workspace.common.sourceRestricted') }}
                  </el-tag>
                </div>
                <div class="muted">
                  {{ customerNameLabel(item.customer_name) }} · {{ t('supplyChain.workspace.common.specification') }}: {{ readableSpecification(item.specification) || t('supplyChain.workspace.common.unset') }} ·
                  {{ t('supplyChain.workspace.common.price') }}: {{ priceText(item) || t('supplyChain.workspace.common.unset') }} ·
                  {{ t('supplyChain.workspace.common.sourceAccount') }}: {{ sourceAccountLabel(item.source_account_id, item.source_account_name) }}
                </div>
                <div
                  v-if="itemLocationText(item) || itemValidityText(item)"
                  class="muted"
                  data-testid="customer360-item-meta"
                >
                  <span v-if="itemLocationText(item)">{{ t('supplyChain.workspace.common.location') }}: {{ itemLocationText(item) }}</span>
                  <span v-if="itemLocationText(item) && itemValidityText(item)"> · </span>
                  <span v-if="itemValidityText(item)">{{ t('supplyChain.workspace.common.validity') }}: {{ itemValidityText(item) }}</span>
                </div>
                <div
                  v-for="(evidence, index) in item.evidence || []"
                  :key="index"
                  class="evidence-line"
                >
                  <CollapsibleText :text="evidence.excerpt || t('supplyChain.workspace.common.unset')" />
                  <span class="muted">
                    {{ t('supplyChain.workspace.common.account') }}: {{ sourceAccountLabel(evidence.source_account_id, evidence.source_account_name) }} ·
                    {{ t('supplyChain.workspace.common.author') }}: {{ evidenceAuthorLabel(evidence, item.customer_name) }} ·
                    {{ t('supplyChain.workspace.common.sourceTime') }}: {{ evidenceTimeLabel(evidence) }}
                  </span>
                </div>
                <div
                  v-if="(item.matches || []).length"
                  class="detail-block"
                >
                  <span class="detail-label">{{ t('supplyChain.workspace.common.matches') }} ({{ item.visible_match_count ?? item.matches.length }})</span>
                  <div
                    v-for="match in item.matches"
                    :key="match.pair_id"
                    class="match-line"
                  >
                    <span>{{ roleLabel(match.counterpart.role) }} · {{ customerNameLabel(match.counterpart.customer_name) }} · {{ match.counterpart.title }}</span>
                    <span class="muted">{{ readableSpecification(match.counterpart.specification) || t('supplyChain.workspace.common.unset') }} / {{ priceText(match.counterpart) || t('supplyChain.workspace.common.unset') }} · {{ t('supplyChain.workspace.common.sourceAccount') }}: {{ sourceAccountLabel(match.counterpart.source_account_id, match.counterpart.source_account_name) }}</span>
                    <el-tag
                      v-if="match.counterpart.source_restricted"
                      size="small"
                      type="warning"
                    >
                      {{ t('supplyChain.workspace.common.sourceRestricted') }}
                    </el-tag>
                    <el-button
                      link
                      type="primary"
                      @click="navigateCustomer(match.counterpart.customer_id)"
                    >
                      {{ t('supplyChain.workspace.common.counterpart') }}
                    </el-button>
                  </div>
                </div>
              </div>
              <div class="pager-row">
                <el-button
                  data-testid="customer360-buyer-prev"
                  :disabled="c360.pages.buyer <= 1"
                  @click="changeCustomer360Page('buyer', -1)"
                >
                  {{ t('supplyChain.workspace.common.prev') }}
                </el-button>
                <span data-testid="customer360-buyer-page">{{ t('supplyChain.workspace.customer360.buyerPage', { page: c360.pages.buyer }) }}</span>
                <el-button
                  data-testid="customer360-buyer-next"
                  :disabled="!c360.data.buyer.has_more"
                  @click="changeCustomer360Page('buyer', 1)"
                >
                  {{ t('supplyChain.workspace.common.next') }}
                </el-button>
              </div>
            </el-card>

            <el-card
              shadow="never"
              class="role-list"
              data-testid="customer360-seller"
            >
              <template #header>
                <div class="list-header">
                  <span>{{ t('supplyChain.workspace.customer360.sellerList') }}</span>
                  <span data-testid="customer360-seller-count">
                    {{ t('supplyChain.workspace.common.sellerCount', { customers: c360.data.seller.total_customers, items: c360.data.seller.total_items }) }}
                  </span>
                </div>
              </template>
              <div
                v-if="!c360.data.seller.items.length"
                class="empty-text"
                data-testid="customer360-seller-empty"
              >
                {{ t('supplyChain.workspace.customer360.empty') }}
              </div>
              <div
                v-for="item in c360.data.seller.items"
                :key="item.item_id"
                class="item-card"
                data-testid="customer360-seller-item"
              >
                <div class="item-head">
                  <strong>{{ item.title }}</strong>
                  <el-tag
                    v-if="item.historical"
                    size="small"
                    type="info"
                  >
                    {{ t('supplyChain.workspace.common.historicalYes') }}
                  </el-tag>
                  <el-tag
                    v-if="item.source_restricted"
                    size="small"
                    type="warning"
                  >
                    {{ t('supplyChain.workspace.common.sourceRestricted') }}
                  </el-tag>
                </div>
                <div class="muted">
                  {{ customerNameLabel(item.customer_name) }} · {{ t('supplyChain.workspace.common.specification') }}: {{ readableSpecification(item.specification) || t('supplyChain.workspace.common.unset') }} ·
                  {{ t('supplyChain.workspace.common.price') }}: {{ priceText(item) || t('supplyChain.workspace.common.unset') }} ·
                  {{ t('supplyChain.workspace.common.sourceAccount') }}: {{ sourceAccountLabel(item.source_account_id, item.source_account_name) }}
                </div>
                <div
                  v-if="itemLocationText(item) || itemValidityText(item)"
                  class="muted"
                  data-testid="customer360-item-meta"
                >
                  <span v-if="itemLocationText(item)">{{ t('supplyChain.workspace.common.location') }}: {{ itemLocationText(item) }}</span>
                  <span v-if="itemLocationText(item) && itemValidityText(item)"> · </span>
                  <span v-if="itemValidityText(item)">{{ t('supplyChain.workspace.common.validity') }}: {{ itemValidityText(item) }}</span>
                </div>
                <div
                  v-for="(evidence, index) in item.evidence || []"
                  :key="index"
                  class="evidence-line"
                >
                  <CollapsibleText :text="evidence.excerpt || t('supplyChain.workspace.common.unset')" />
                  <span class="muted">
                    {{ t('supplyChain.workspace.common.account') }}: {{ sourceAccountLabel(evidence.source_account_id, evidence.source_account_name) }} ·
                    {{ t('supplyChain.workspace.common.author') }}: {{ evidenceAuthorLabel(evidence, item.customer_name) }} ·
                    {{ t('supplyChain.workspace.common.sourceTime') }}: {{ evidenceTimeLabel(evidence) }}
                  </span>
                </div>
                <div
                  v-if="(item.matches || []).length"
                  class="detail-block"
                >
                  <span class="detail-label">{{ t('supplyChain.workspace.common.matches') }} ({{ item.visible_match_count ?? item.matches.length }})</span>
                  <div
                    v-for="match in item.matches"
                    :key="match.pair_id"
                    class="match-line"
                  >
                    <span>{{ roleLabel(match.counterpart.role) }} · {{ customerNameLabel(match.counterpart.customer_name) }} · {{ match.counterpart.title }}</span>
                    <span class="muted">{{ readableSpecification(match.counterpart.specification) || t('supplyChain.workspace.common.unset') }} / {{ priceText(match.counterpart) || t('supplyChain.workspace.common.unset') }} · {{ t('supplyChain.workspace.common.sourceAccount') }}: {{ sourceAccountLabel(match.counterpart.source_account_id, match.counterpart.source_account_name) }}</span>
                    <el-tag
                      v-if="match.counterpart.source_restricted"
                      size="small"
                      type="warning"
                    >
                      {{ t('supplyChain.workspace.common.sourceRestricted') }}
                    </el-tag>
                    <el-button
                      link
                      type="primary"
                      @click="navigateCustomer(match.counterpart.customer_id)"
                    >
                      {{ t('supplyChain.workspace.common.counterpart') }}
                    </el-button>
                  </div>
                </div>
              </div>
              <div class="pager-row">
                <el-button
                  data-testid="customer360-seller-prev"
                  :disabled="c360.pages.seller <= 1"
                  @click="changeCustomer360Page('seller', -1)"
                >
                  {{ t('supplyChain.workspace.common.prev') }}
                </el-button>
                <span data-testid="customer360-seller-page">{{ t('supplyChain.workspace.customer360.sellerPage', { page: c360.pages.seller }) }}</span>
                <el-button
                  data-testid="customer360-seller-next"
                  :disabled="!c360.data.seller.has_more"
                  @click="changeCustomer360Page('seller', 1)"
                >
                  {{ t('supplyChain.workspace.common.next') }}
                </el-button>
              </div>
            </el-card>
          </div>
        </template>
      </template>
    </el-card>

    <el-card
      v-if="activeMode === 'search'"
      class="section-gap"
      shadow="never"
      data-testid="workspace-search"
    >
      <template #header>
        <div class="card-head">
          <div>
            <span class="card-title">{{ t('supplyChain.workspace.search.title') }}</span>
            <span class="card-hint">{{ t('supplyChain.workspace.search.hint') }}</span>
          </div>
        </div>
      </template>
      <div class="filter-row">
        <el-input
          v-model="searchFilters.keyword"
          data-testid="search-keyword"
          :placeholder="t('supplyChain.workspace.search.keywordPlaceholder')"
          clearable
          style="width: 180px"
        />
        <el-input
          v-model="searchFilters.specification"
          data-testid="search-specification"
          :placeholder="t('supplyChain.workspace.search.specificationPlaceholder')"
          clearable
          style="width: 150px"
        />
        <el-input
          v-model="searchFilters.price"
          data-testid="search-price"
          :placeholder="t('supplyChain.workspace.search.pricePlaceholder')"
          clearable
          style="width: 140px"
        />
        <el-input
          v-model="searchFilters.priceMin"
          data-testid="search-price-min"
          :placeholder="t('supplyChain.workspace.search.priceMin')"
          clearable
          style="width: 140px"
        />
        <el-input
          v-model="searchFilters.priceMax"
          data-testid="search-price-max"
          :placeholder="t('supplyChain.workspace.search.priceMax')"
          clearable
          style="width: 140px"
        />
        <el-input
          v-model="searchFilters.currency"
          data-testid="search-currency"
          :placeholder="t('supplyChain.workspace.search.currency')"
          clearable
          style="width: 120px"
        />
        <el-input
          v-model="searchFilters.unit"
          data-testid="search-unit"
          :placeholder="t('supplyChain.workspace.search.unit')"
          clearable
          style="width: 120px"
        />
        <el-input
          v-model="searchFilters.location"
          data-testid="search-location"
          :placeholder="t('supplyChain.workspace.search.locationPlaceholder')"
          clearable
          style="width: 140px"
        />
        <el-input
          v-model="searchFilters.validFrom"
          data-testid="search-valid-from"
          :placeholder="t('supplyChain.workspace.search.validFrom')"
          clearable
          style="width: 150px"
        />
        <el-input
          v-model="searchFilters.validUntil"
          data-testid="search-valid-until"
          :placeholder="t('supplyChain.workspace.search.validUntil')"
          clearable
          style="width: 150px"
        />
        <el-select
          v-model="searchFilters.role"
          data-testid="search-role"
          style="width: 150px"
        >
          <el-option
            :label="t('supplyChain.workspace.search.allRoles')"
            value=""
          />
          <el-option
            :label="t('supplyChain.workspace.roles.buyer')"
            value="buyer"
          />
          <el-option
            :label="t('supplyChain.workspace.roles.seller')"
            value="seller"
          />
        </el-select>
        <el-select
          v-model="searchFilters.status"
          data-testid="search-status"
          style="width: 160px"
        >
          <el-option
            :label="t('supplyChain.workspace.status.all')"
            value=""
          />
          <el-option
            v-for="status in itemStatuses"
            :key="status"
            :label="statusLabel(status)"
            :value="status"
          />
        </el-select>
        <el-checkbox
          v-model="searchFilters.includeHistorical"
          data-testid="search-history"
        >
          {{ t('supplyChain.workspace.search.includeHistorical') }}
        </el-checkbox>
        <el-button
          type="primary"
          :loading="searchLoading"
          data-testid="search-submit"
          @click="submitSearch"
        >
          {{ t('supplyChain.workspace.search.submit') }}
        </el-button>
        <el-button
          data-testid="search-reset"
          @click="resetSearch"
        >
          {{ t('supplyChain.workspace.search.reset') }}
        </el-button>
      </div>
      <el-alert
        v-if="searchError"
        data-testid="search-error"
        :title="searchError"
        type="error"
        :closable="false"
        show-icon
        class="section-gap"
      />
      <template v-if="searchLoaded">
        <div
          class="search-summary"
          data-testid="search-totals"
        >
          {{ t('supplyChain.workspace.search.totalSummary', {
            buyerCustomers: searchResult.buyer.total_customers,
            buyerItems: searchResult.buyer.total_items,
            sellerCustomers: searchResult.seller.total_customers,
            sellerItems: searchResult.seller.total_items
          }) }}
        </div>
        <el-alert
          v-if="searchResult.truncated || searchResult.coverage !== 'complete'"
          data-testid="search-coverage"
          :title="coverageLabel(searchResult.coverage)"
          :description="searchResult.truncated ? t('supplyChain.workspace.search.truncated') : ''"
          type="info"
          :closable="false"
          show-icon
        />
        <div
          class="search-summary muted"
          data-testid="search-visible-summary"
        >
          {{ t('supplyChain.workspace.search.visibleSummary', { customers: searchCustomerGroups.length, items: searchHitItems.length }) }}
        </div>
        <el-alert
          v-if="searchResult.status === 'restricted'"
          data-testid="search-restricted"
          :title="t('supplyChain.workspace.search.restrictedTitle')"
          :description="t('supplyChain.workspace.search.restrictedDescription')"
          type="warning"
          :closable="false"
          show-icon
          class="section-gap"
        />
        <el-alert
          v-else-if="searchResult.status === 'failed' || searchResult.task_status === 'failed'"
          data-testid="search-failed"
          :title="t('supplyChain.workspace.search.failedTitle')"
          type="error"
          :closable="false"
          show-icon
          class="section-gap"
        />
        <el-alert
          v-else-if="searchResult.status === 'processing' || searchResult.task_status === 'pending' || searchResult.task_status === 'running'"
          data-testid="search-processing"
          :title="t('supplyChain.workspace.search.processingTitle')"
          :description="t('supplyChain.workspace.search.processingDescription')"
          type="info"
          :closable="false"
          show-icon
          class="section-gap"
        />
        <div
          v-else-if="!searchCustomerGroups.length"
          class="empty-text"
          data-testid="search-empty"
        >
          {{ searchResult.status === 'no_visible_match' ? t('supplyChain.workspace.search.noMatchTitle') : t('supplyChain.workspace.search.empty') }}
        </div>
        <div
          v-for="group in searchCustomerGroups"
          :key="group.customerId"
          class="group-card"
          :data-testid="`search-group-${group.customerId}`"
        >
          <div class="group-head">
            <div>
              <strong>{{ customerNameLabel(group.customerName) }}</strong>
              <span class="muted"> · {{ t('supplyChain.workspace.search.hitCount', { count: group.items.length }) }}</span>
            </div>
            <div class="group-actions">
              <el-button
                link
                type="primary"
                @click="navigateCustomer(group.customerId)"
              >
                {{ t('supplyChain.workspace.common.customer360') }}
              </el-button>
              <el-button
                link
                type="primary"
                @click="navigateCrmProfile(group.customerId)"
              >
                {{ t('supplyChain.workspace.common.crmProfile') }}
              </el-button>
              <el-button
                data-testid="search-group-toggle"
                @click="toggleSearchGroup(group.customerId)"
              >
                {{ isSearchExpanded(group.customerId) ? t('supplyChain.workspace.common.collapse') : t('supplyChain.workspace.common.expand') }}
              </el-button>
            </div>
          </div>
          <div
            v-if="isSearchExpanded(group.customerId)"
            class="group-body"
          >
            <div
              v-for="item in group.items"
              :key="`${item.role}-${item.item_id}`"
              class="item-card"
            >
              <div class="item-head">
                <el-tag size="small">
                  {{ roleLabel(item.role) }}
                </el-tag>
                <strong>{{ item.title }}</strong>
                <el-tag
                  v-if="item.historical"
                  size="small"
                  type="info"
                >
                  {{ t('supplyChain.workspace.common.historicalYes') }}
                </el-tag>
                <el-tag
                  v-if="item.source_restricted"
                  size="small"
                  type="warning"
                >
                  {{ t('supplyChain.workspace.common.sourceRestricted') }}
                </el-tag>
              </div>
              <div class="muted">
                {{ t('supplyChain.workspace.common.specification') }}: {{ readableSpecification(item.specification) || t('supplyChain.workspace.common.unset') }} ·
                {{ t('supplyChain.workspace.common.price') }}: {{ priceText(item) || t('supplyChain.workspace.common.unset') }} ·
                {{ t('supplyChain.workspace.common.sourceAccount') }}: {{ sourceAccountLabel(item.source_account_id, item.source_account_name) }}
              </div>
              <div
                v-for="(evidence, index) in item.evidence || []"
                :key="index"
                class="evidence-line"
              >
                <CollapsibleText :text="evidence.excerpt || t('supplyChain.workspace.common.unset')" />
                <span class="muted">
                  {{ t('supplyChain.workspace.common.author') }}: {{ evidenceAuthorLabel(evidence, item.customer_name) }} ·
                  {{ t('supplyChain.workspace.common.sourceAccount') }}: {{ sourceAccountLabel(evidence.source_account_id, evidence.source_account_name) }} ·
                  {{ t('supplyChain.workspace.common.sourceTime') }}: {{ evidenceTimeLabel(evidence) }}
                </span>
              </div>
              <div
                v-if="(item.matches || []).length"
                class="detail-block"
              >
                <span class="detail-label">{{ t('supplyChain.workspace.common.matches') }} ({{ item.visible_match_count ?? item.matches.length }})</span>
                <div
                  v-for="match in item.matches"
                  :key="match.pair_id"
                  class="match-line"
                >
                  <span>{{ roleLabel(match.counterpart.role) }} · {{ customerNameLabel(match.counterpart.customer_name) }} · {{ match.counterpart.title }}</span>
                  <span class="muted">{{ readableSpecification(match.counterpart.specification) || t('supplyChain.workspace.common.unset') }} / {{ priceText(match.counterpart) || t('supplyChain.workspace.common.unset') }}</span>
                </div>
              </div>
            </div>
          </div>
        </div>
        <div
          class="pager-row"
          data-testid="search-buyer-pager"
        >
          <el-button
            data-testid="search-buyer-prev"
            :disabled="searchFilters.pages.buyer <= 1"
            @click="changeSearchPage('buyer', -1)"
          >
            {{ t('supplyChain.workspace.common.prev') }}
          </el-button>
          <span data-testid="search-buyer-page">{{ t('supplyChain.workspace.search.rolePage', { role: roleLabel('buyer'), page: searchFilters.pages.buyer }) }}</span>
          <el-button
            data-testid="search-buyer-next"
            :disabled="!searchResult.buyer.has_more"
            @click="changeSearchPage('buyer', 1)"
          >
            {{ t('supplyChain.workspace.common.next') }}
          </el-button>
        </div>
        <div
          class="pager-row"
          data-testid="search-seller-pager"
        >
          <el-button
            data-testid="search-seller-prev"
            :disabled="searchFilters.pages.seller <= 1"
            @click="changeSearchPage('seller', -1)"
          >
            {{ t('supplyChain.workspace.common.prev') }}
          </el-button>
          <span data-testid="search-seller-page">{{ t('supplyChain.workspace.search.rolePage', { role: roleLabel('seller'), page: searchFilters.pages.seller }) }}</span>
          <el-button
            data-testid="search-seller-next"
            :disabled="!searchResult.seller.has_more"
            @click="changeSearchPage('seller', 1)"
          >
            {{ t('supplyChain.workspace.common.next') }}
          </el-button>
        </div>
      </template>
    </el-card>

    <el-card
      v-if="activeMode === 'chat'"
      class="section-gap"
      shadow="never"
      data-testid="workspace-chat"
    >
      <template #header>
        <div class="card-head">
          <div>
            <span class="card-title">{{ t('supplyChain.workspace.chat.title') }}</span>
            <span class="card-hint">{{ t('supplyChain.workspace.chat.hint') }}</span>
          </div>
        </div>
      </template>
      <div class="filter-row">
        <el-input
          v-model="chatFilters.sessionId"
          data-testid="chat-session"
          :placeholder="t('supplyChain.workspace.chat.sessionPlaceholder')"
          clearable
          style="width: 200px"
        />
        <el-input
          v-model="chatFilters.messageId"
          data-testid="chat-message"
          :placeholder="t('supplyChain.workspace.chat.messagePlaceholder')"
          clearable
          style="width: 200px"
        />
        <el-select
          v-model="chatFilters.role"
          data-testid="chat-role"
          clearable
          style="width: 140px"
          @change="submitChatLoad"
        >
          <el-option
            :label="t('supplyChain.workspace.search.allRoles')"
            value=""
          />
          <el-option
            :label="t('supplyChain.workspace.roles.buyer')"
            value="buyer"
          />
          <el-option
            :label="t('supplyChain.workspace.roles.seller')"
            value="seller"
          />
        </el-select>
        <el-button
          type="primary"
          :loading="chatLoading"
          data-testid="chat-load"
          @click="submitChatLoad"
        >
          {{ t('supplyChain.workspace.chat.load') }}
        </el-button>
      </div>
      <el-alert
        v-if="chatError"
        data-testid="chat-error"
        :title="chatError"
        type="error"
        :closable="false"
        show-icon
        class="section-gap"
      />
      <template v-if="chatLoaded">
        <el-alert
          v-if="chatResult.status === 'restricted'"
          data-testid="chat-restricted"
          :title="t('supplyChain.workspace.chat.restricted')"
          :description="t('supplyChain.workspace.chat.restrictedDescription')"
          type="warning"
          :closable="false"
          show-icon
          class="section-gap"
        />
        <el-alert
          v-else-if="chatResult.status === 'failed' || chatResult.task_status === 'failed'"
          data-testid="chat-failed"
          :title="t('supplyChain.workspace.chat.failedTitle')"
          type="error"
          :closable="false"
          show-icon
          class="section-gap"
        />
        <el-alert
          v-else-if="chatResult.status === 'processing' || chatResult.task_status === 'pending' || chatResult.task_status === 'running'"
          data-testid="chat-processing"
          :title="t('supplyChain.workspace.customer360.processingTitle')"
          :description="t('supplyChain.workspace.customer360.processingDescription')"
          type="info"
          :closable="false"
          show-icon
          class="section-gap"
        />
        <div
          v-if="!chatGroups.length && chatResult.status !== 'restricted' && chatResult.status !== 'failed' && chatResult.status !== 'processing' && chatResult.task_status !== 'failed' && chatResult.task_status !== 'pending' && chatResult.task_status !== 'running'"
          class="empty-text"
          data-testid="chat-empty"
        >
          {{ t('supplyChain.workspace.chat.empty') }}
        </div>
        <div
          v-for="(group, groupIndex) in chatGroups"
          :key="group.key"
          class="group-card"
          :data-testid="`chat-group-${groupIndex}`"
        >
          <div class="group-head">
            <div>
              <CollapsibleText :text="group.evidence?.excerpt || t('supplyChain.workspace.common.noData')" />
              <div
                v-if="group.evidence"
                class="muted"
              >
                {{ t('supplyChain.workspace.chat.speaker') }}: {{ evidenceAuthorLabel(group.evidence, group.items[0]?.customer_name) }} ·
                {{ t('supplyChain.workspace.common.account') }}: {{ sourceAccountLabel(group.evidence.source_account_id, group.evidence.source_account_name) }} ·
                {{ t('supplyChain.workspace.common.sourceTime') }}: {{ evidenceTimeLabel(group.evidence) }}
              </div>
            </div>
            <el-button
              :data-testid="`chat-toggle-${groupIndex}`"
              @click="toggleChatGroup(group.key)"
            >
              {{ isChatExpanded(group.key) ? t('supplyChain.workspace.common.collapse') : t('supplyChain.workspace.common.expand') }}
            </el-button>
          </div>
          <div
            v-if="isChatExpanded(group.key)"
            class="group-body"
          >
            <div class="detail-block">
              {{ t('supplyChain.workspace.chat.itemsCount', { count: group.items.length }) }}
            </div>
            <div
              v-for="entry in group.items"
              :key="`${entry.role}-${entry.item_id}`"
              class="item-card"
            >
              <div class="item-head">
                <el-tag size="small">
                  {{ roleLabel(entry.role) }}
                </el-tag>
                <strong>{{ entry.title }}</strong>
                <span class="muted">{{ customerNameLabel(entry.customer_name) }}</span>
              </div>
              <div class="muted">
                {{ t('supplyChain.workspace.common.specification') }}: {{ readableSpecification(entry.specification) || t('supplyChain.workspace.common.unset') }} ·
                {{ t('supplyChain.workspace.common.price') }}: {{ priceText(entry) || t('supplyChain.workspace.common.unset') }}
              </div>
              <div
                v-if="(entry.matches || []).length"
                class="detail-block"
              >
                <span class="detail-label">{{ t('supplyChain.workspace.common.matches') }} ({{ entry.visible_match_count ?? entry.matches.length }})</span>
                <div
                  v-for="match in entry.matches"
                  :key="match.pair_id"
                  class="match-line"
                >
                  <span>{{ roleLabel(match.counterpart.role) }} · {{ customerNameLabel(match.counterpart.customer_name) }} · {{ match.counterpart.title }}</span>
                  <span class="muted">{{ readableSpecification(match.counterpart.specification) || t('supplyChain.workspace.common.unset') }} / {{ priceText(match.counterpart) || t('supplyChain.workspace.common.unset') }}</span>
                  <el-button
                    link
                    type="primary"
                    @click="navigateCustomer(match.counterpart.customer_id, group.evidence)"
                  >
                    {{ t('supplyChain.workspace.common.counterpart') }}
                  </el-button>
                </div>
              </div>
              <div class="link-row">
                <el-button
                  link
                  type="primary"
                  @click="navigateCustomer(entry.customer_id, group.evidence)"
                >
                  {{ t('supplyChain.workspace.common.customer360') }}
                </el-button>
                <el-button
                  link
                  type="primary"
                  @click="navigateCrmProfile(entry.customer_id, group.evidence)"
                >
                  {{ t('supplyChain.workspace.common.crmProfile') }}
                </el-button>
                <el-button
                  v-if="group.evidence"
                  link
                  type="primary"
                  @click="navigateEvidence(entry.customer_id, group.evidence, 'sourceHistory')"
                >
                  {{ t('supplyChain.workspace.common.sourceHistory') }}
                </el-button>
                <el-button
                  v-if="group.evidence"
                  link
                  type="primary"
                  @click="navigateEvidence(entry.customer_id, group.evidence, 'messageHub')"
                >
                  {{ t('supplyChain.workspace.common.messageHub') }}
                </el-button>
              </div>
            </div>
          </div>
        </div>
        <div
          v-if="chatLoaded && chatResult.status !== 'restricted' && chatResult.status !== 'failed' && chatResult.status !== 'processing' && chatResult.task_status !== 'failed' && chatResult.task_status !== 'pending' && chatResult.task_status !== 'running'"
          class="pager-row"
          data-testid="chat-buyer-pager"
        >
          <el-button
            data-testid="chat-buyer-prev"
            :disabled="chatFilters.buyerPage <= 1"
            @click="changeChatPage('buyer', -1)"
          >
            {{ t('supplyChain.workspace.common.prev') }}
          </el-button>
          <span data-testid="chat-buyer-page">{{ t('supplyChain.workspace.search.rolePage', { role: roleLabel('buyer'), page: chatFilters.buyerPage }) }}</span>
          <el-button
            data-testid="chat-buyer-next"
            :disabled="!chatResult.buyer.has_more"
            @click="changeChatPage('buyer', 1)"
          >
            {{ t('supplyChain.workspace.common.next') }}
          </el-button>
        </div>
        <div
          v-if="chatLoaded && chatResult.status !== 'restricted' && chatResult.status !== 'failed' && chatResult.status !== 'processing' && chatResult.task_status !== 'failed' && chatResult.task_status !== 'pending' && chatResult.task_status !== 'running'"
          class="pager-row"
          data-testid="chat-seller-pager"
        >
          <el-button
            data-testid="chat-seller-prev"
            :disabled="chatFilters.sellerPage <= 1"
            @click="changeChatPage('seller', -1)"
          >
            {{ t('supplyChain.workspace.common.prev') }}
          </el-button>
          <span data-testid="chat-seller-page">{{ t('supplyChain.workspace.search.rolePage', { role: roleLabel('seller'), page: chatFilters.sellerPage }) }}</span>
          <el-button
            data-testid="chat-seller-next"
            :disabled="!chatResult.seller.has_more"
            @click="changeChatPage('seller', 1)"
          >
            {{ t('supplyChain.workspace.common.next') }}
          </el-button>
        </div>
      </template>
    </el-card>

    <el-card
      v-if="activeMode === 'lead'"
      class="section-gap"
      shadow="never"
      data-testid="workspace-lead"
    >
      <template #header>
        <div class="card-head">
          <div>
            <span class="card-title">{{ t('supplyChain.workspace.lead.title') }}</span>
            <span class="card-hint">{{ t('supplyChain.workspace.lead.hint') }}</span>
          </div>
        </div>
      </template>
      <div class="filter-row">
        <el-input
          v-model="lead.notificationId"
          data-testid="lead-notification-id"
          :placeholder="t('supplyChain.workspace.lead.notificationIdPlaceholder')"
          clearable
          style="width: 200px"
        />
        <el-input
          v-model="lead.recipientId"
          data-testid="lead-recipient-id"
          :placeholder="t('supplyChain.workspace.lead.recipientIdPlaceholder')"
          clearable
          style="width: 170px"
        />
        <el-input
          v-model="lead.customerId"
          data-testid="lead-customer-id"
          :placeholder="t('supplyChain.workspace.lead.customerIdPlaceholder')"
          clearable
          style="width: 200px"
        />
        <el-button
          type="primary"
          :loading="lead.loading"
          data-testid="lead-load"
          @click="loadLeadContext()"
        >
          {{ t('supplyChain.workspace.lead.load') }}
        </el-button>
      </div>
      <el-alert
        v-if="lead.error"
        data-testid="lead-error"
        :title="lead.error"
        type="error"
        :closable="false"
        show-icon
        class="section-gap"
      />
      <template v-if="lead.loaded">
        <div class="lead-toolbar">
          <div>
            <span class="detail-label">{{ t('supplyChain.workspace.lead.readState') }}:</span>
            <el-tag
              data-testid="lead-read-state"
              :type="lead.notificationRead ? 'success' : 'info'"
            >
              {{ lead.notificationRead ? t('supplyChain.workspace.lead.notificationRead') : t('supplyChain.workspace.lead.notificationUnread') }}
            </el-tag>
          </div>
          <el-button
            data-testid="lead-mark-read"
            :disabled="lead.notificationRead"
            @click="markNotificationRead"
          >
            {{ t('supplyChain.workspace.lead.notificationReadLabel') }}
          </el-button>
          <el-button
            data-testid="lead-open"
            @click="loadLeadContext({ recordOpen: true })"
          >
            {{ t('supplyChain.workspace.lead.openDetail') }}
          </el-button>
          <div>
            <span class="detail-label">{{ t('supplyChain.workspace.common.status') }}:</span>
            <el-tag
              data-testid="lead-status"
              type="warning"
            >
              {{ leadStatusLabel(lead.status) }}
            </el-tag>
          </div>
          <div>
            <span class="detail-label">{{ t('supplyChain.workspace.lead.detailKind') }}:</span>
            <el-tag
              data-testid="lead-detail-kind"
              :type="leadRestricted ? 'warning' : 'success'"
            >
              {{ leadRestricted ? t('supplyChain.workspace.lead.safeTaskKind') : t('supplyChain.workspace.lead.fullKind') }}
            </el-tag>
          </div>
        </div>

        <el-alert
          v-if="leadRestricted"
          data-testid="lead-restricted"
          :title="t('supplyChain.workspace.lead.restrictedTitle')"
          :description="t('supplyChain.workspace.lead.restrictedDescription')"
          type="warning"
          :closable="false"
          show-icon
          class="section-gap"
        >
          <div data-testid="lead-safe-task">
            {{ leadSafeTaskText }}
          </div>
        </el-alert>
        <template v-else>
          <div class="lead-links">
            <el-button
              link
              type="primary"
              data-testid="lead-link-customer360"
              @click="navigateCustomer(leadLinksCustomerId, firstLeadEvidence())"
            >
              {{ t('supplyChain.workspace.lead.customer360Link') }}
            </el-button>
            <el-button
              link
              type="primary"
              data-testid="lead-link-crm-profile"
              @click="navigateCrmProfile(leadLinksCustomerId, firstLeadEvidence())"
            >
              {{ t('supplyChain.workspace.lead.crmProfileLink') }}
            </el-button>
            <el-button
              link
              type="primary"
              data-testid="lead-link-source-history"
              @click="navigateLeadSource(firstLeadEvidence())"
            >
              {{ t('supplyChain.workspace.lead.sourceHistoryLink') }}
            </el-button>
            <el-button
              link
              type="primary"
              data-testid="lead-link-message-hub"
              @click="navigateLeadMessageHub(firstLeadEvidence())"
            >
              {{ t('supplyChain.workspace.lead.messageHubLink') }}
            </el-button>
          </div>
          <div
            class="search-summary"
            data-testid="lead-match-meta"
          >
            <span>{{ t('supplyChain.workspace.lead.matchStatus') }}: {{ leadMatchStatusText }}</span>
          </div>
          <div class="dual-lists">
            <el-card
              v-for="sideEntry in leadSides"
              :key="sideEntry.key"
              shadow="never"
              class="role-list"
              :data-testid="sideEntry.key === 'buyer' ? 'lead-trigger-list' : 'lead-counterpart-list'"
            >
              <template #header>
                <div class="list-header">
                  <span>{{ sideEntry.title }}</span>
                  <span class="muted">{{ customerNameLabel(sideEntry.side.customer_name) }}</span>
                </div>
              </template>
              <div
                class="item-card"
                data-testid="lead-side-item"
              >
                <div class="item-head">
                  <el-tag size="small">
                    {{ roleLabel(sideEntry.side.role || sideEntry.key) }}
                  </el-tag>
                  <strong>{{ sideEntry.side.item_name }}</strong>
                </div>
                <div class="muted">
                  {{ customerNameLabel(sideEntry.side.customer_name) }} ·
                  {{ t('supplyChain.workspace.common.account') }}: {{ sourceAccountLabel(sideEntry.side.account_id, sideEntry.side.account_name) }} ·
                  {{ t('supplyChain.workspace.lead.channel') }}: {{ sideEntry.side.channel || t('supplyChain.workspace.common.unset') }}
                </div>
                <div class="muted">
                  {{ t('supplyChain.workspace.common.specification') }}: {{ readableSpecification(sideEntry.side.specification) || t('supplyChain.workspace.common.unset') }} ·
                  {{ t('supplyChain.workspace.common.price') }}: {{ sideEntry.side.price || t('supplyChain.workspace.common.unset') }} ·
                  {{ t('supplyChain.workspace.lead.timeLocation') }}: {{ sideEntry.side.time_location || t('supplyChain.workspace.common.unset') }}
                </div>
                <div
                  class="detail-block"
                  data-testid="lead-compare"
                >
                  {{ t('supplyChain.workspace.lead.compareSame', {
                    spec: readableSpecification(sideEntry.side.specification) || t('supplyChain.workspace.common.unset'),
                    price: sideEntry.side.price || t('supplyChain.workspace.common.unset')
                  }) }}
                </div>
                <div
                  v-for="(evidence, evidenceIndex) in sideEntry.side.sources || []"
                  :key="`${evidence.session_id}-${evidence.message_id}-${evidenceIndex}`"
                  class="evidence-line"
                >
                  <CollapsibleText :text="evidence.excerpt || t('supplyChain.workspace.common.unset')" />
                  <span class="muted">
                    {{ t('supplyChain.workspace.common.account') }}: {{ sourceAccountLabel(evidence.source_account_id || sideEntry.side.account_id, sideEntry.side.account_name) }} ·
                    {{ t('supplyChain.workspace.common.author') }}: {{ evidenceAuthorLabel(evidence, sideEntry.side.customer_name) }} ·
                    {{ t('supplyChain.workspace.common.sourceTime') }}: {{ readableEvidenceTime(evidence.occurred_at) || t('supplyChain.workspace.common.unset') }}
                  </span>
                  <el-button
                    link
                    type="primary"
                    :data-testid="sideEntry.key === 'buyer' ? `lead-source-click-trigger-0-${evidenceIndex}` : `lead-source-click-counterpart-0-${evidenceIndex}`"
                    @click="onSourceClick(evidence, sideEntry.side.customer_id, 'sourceHistory')"
                  >
                    {{ t('supplyChain.workspace.common.openSource') }}
                  </el-button>
                </div>
              </div>
            </el-card>
          </div>
        </template>

        <el-card
          shadow="never"
          class="section-gap"
          data-testid="lead-disposition"
        >
          <template #header>
            <span>{{ t('supplyChain.workspace.lead.dispositionTitle') }}</span>
          </template>
          <div class="disposition-row">
            <el-button
              data-testid="disposition-claimed"
              :loading="dispositionLoading === 'claimed'"
              @click="requestDisposition('claimed')"
            >
              {{ t('supplyChain.workspace.actions.claim') }}
            </el-button>
            <el-button
              data-testid="disposition-qualified"
              :loading="dispositionLoading === 'qualified'"
              @click="requestDisposition('qualified')"
            >
              {{ t('supplyChain.workspace.actions.qualified') }}
            </el-button>
            <el-button
              data-testid="disposition-contacted"
              :loading="dispositionLoading === 'contacted'"
              @click="requestDisposition('contacted')"
            >
              {{ t('supplyChain.workspace.actions.contacted') }}
            </el-button>
            <el-button
              type="warning"
              data-testid="disposition-dismissed"
              :loading="dispositionLoading === 'dismissed'"
              @click="requestDisposition('dismissed')"
            >
              {{ t('supplyChain.workspace.actions.dismiss') }}
            </el-button>
            <el-button
              type="success"
              data-testid="disposition-resolved"
              :loading="dispositionLoading === 'resolved'"
              @click="requestDisposition('resolved')"
            >
              {{ t('supplyChain.workspace.actions.resolve') }}
            </el-button>
            <el-button
              data-testid="disposition-reopened"
              :loading="dispositionLoading === 'reopened'"
              @click="requestDisposition('reopened')"
            >
              {{ t('supplyChain.workspace.actions.reopen') }}
            </el-button>
          </div>
          <div
            v-if="dismissDialog.visible"
            class="dismiss-panel"
            data-testid="dismiss-panel"
          >
            <div class="form-title">
              {{ t('supplyChain.workspace.actions.dismissTitle') }}
            </div>
            <el-input
              v-model="dismissDialog.reason"
              type="textarea"
              data-testid="dismiss-reason"
              :placeholder="t('supplyChain.workspace.actions.dismissReasonPlaceholder')"
            />
            <div class="pager-row">
              <el-button
                data-testid="dismiss-cancel"
                @click="dismissDialog.visible = false"
              >
                {{ t('supplyChain.common.cancel') }}
              </el-button>
              <el-button
                type="warning"
                :loading="dismissDialog.saving"
                data-testid="dismiss-submit"
                @click="submitDismiss"
              >
                {{ t('supplyChain.workspace.actions.dismissSubmit') }}
              </el-button>
            </div>
          </div>
        </el-card>

        <el-card
          shadow="never"
          data-testid="lead-timeline"
        >
          <template #header>
            <span>{{ t('supplyChain.workspace.lead.timeline') }}</span>
          </template>
          <div
            v-if="!lead.timeline.length"
            class="empty-text"
          >
            {{ t('supplyChain.workspace.common.noData') }}
          </div>
          <el-timeline v-else>
            <el-timeline-item
              v-for="entry in lead.timeline"
              :key="entry.id"
              :timestamp="formatDisplayTime(entry.time)"
            >
              {{ actionLabel(entry.action) }} ·
              {{ leadStatusLabel(entry.before) }} → {{ leadStatusLabel(entry.after) }}
              <span
                v-if="entry.reason"
                class="muted"
              >· {{ entry.reason }}</span>
            </el-timeline-item>
          </el-timeline>
        </el-card>
      </template>
    </el-card>
  </div>
</template>

<script setup>
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import * as supplyChainApi from '@/api/supplyChain'
import { itemLocationText, itemValidityText, priceText } from '@/utils/supplyChainItem'
import {
  readableAccountName,
  readableAuthorName,
  readableCustomerName,
  readableEvidenceTime,
  readableSessionLabel,
  readableSpecification,
  formatDisplayTime,
  truncateDisplayText
} from '@/utils/supplyChainDisplay'
import CollapsibleText from '@/components/CollapsibleText.vue'
import {
  assistantAnswerLines as formatAssistantAnswerLines,
  assistantEvidenceCards as buildAssistantEvidenceCards,
  assistantEvidenceCounterpartSpecification,
  assistantEvidenceShowsSnippet,
  assistantEvidenceSpecification,
  hasStructuredAssistantEvidence
} from '@/utils/supplyChainAssistant'

const props = defineProps({
  initialMode: { type: String, default: '' },
  notificationId: { type: String, default: '' },
  recipientId: { type: String, default: '' },
  customerId: { type: String, default: '' },
  sourceAccountId: { type: String, default: '' },
  embedded: { type: Boolean, default: false }
})
const emit = defineEmits(['open-customer'])

const { t } = useI18n({ useScope: 'global' })
const route = useRoute()
const router = useRouter()

const visibleModes = ['library', 'customer360', 'search', 'chat']
const allModes = [...visibleModes, 'lead']
const itemStatuses = ['active', 'review_required', 'paused', 'fulfilled', 'withdrawn', 'expired', 'archived']
const pageSize = 20
const loadError = ref('')
const assistant = reactive({
  open: false,
  question: '',
  sessionId: '',
  loading: false,
  status: '',
  answer: '',
  evidence: [],
  citedRefs: [],
  error: ''
})

const assistantAnswerLines = computed(() => formatAssistantAnswerLines(assistant.answer))
const assistantEvidenceCards = computed(() => buildAssistantEvidenceCards(assistant.evidence, assistant.citedRefs))
const assistantCitedCount = computed(() => assistantEvidenceCards.value.filter(entry => entry.cited).length)
const assistantSpecification = entry => assistantEvidenceSpecification(entry)
const assistantCounterpartSpecification = entry => assistantEvidenceCounterpartSpecification(entry)

function assistantStatusTagType(status) {
  if (status === 'ok') return 'success'
  if (status === 'model_unavailable') return 'danger'
  return 'warning'
}

function assistantRoleLabel(role) {
  if (role === 'buyer') return t('supplyChain.workspace.roles.buyer')
  if (role === 'seller') return t('supplyChain.workspace.roles.seller')
  return ''
}

function assistantEvidenceNavigation(entry) {
  return {
    source_account_id: entry?.account_id || '',
    session_id: entry?.session_id || '',
    message_id: entry?.message_id || '',
    author_id: entry?.author_id || ''
  }
}

function navigateAssistantMessage(entry) {
  const query = {}
  if (entry?.account_id) query.account_id = entry.account_id
  if (entry?.session_id) query.conversation_id = entry.session_id
  if (entry?.author_id) query.sender_id = entry.author_id
  pushRoute({ path: '/messageHub/list', query })
}

function toggleAssistant() {
  assistant.open = !assistant.open
}

function assistantSourceLabel(source) {
  const key = `supplyChain.workspace.assistant.sources.${source}`
  const label = t(key)
  return label === key ? t('supplyChain.workspace.assistant.sources.unset') : label
}

function assistantPermissionLabel(permission) {
  const key = `supplyChain.workspace.assistant.permissions.${permission}`
  const label = t(key)
  return label === key ? t('supplyChain.workspace.assistant.permissions.unset') : label
}

function assistantStatusText(status) {
  const key = `supplyChain.workspace.assistant.status.${status}`
  const label = t(key)
  return label === key ? (status || t('supplyChain.workspace.common.unset')) : label
}

async function askAssistant() {
  const question = assistant.question.trim()
  if (!question) {
    ElMessage.warning(t('supplyChain.workspace.assistant.questionRequired'))
    return
  }
  assistant.loading = true
  assistant.error = ''
  try {
    const payload = await supplyChainApi.askCrmAssistant({
      question,
      session_id: assistant.sessionId || undefined
    })
    assistant.sessionId = payload?.session_id || assistant.sessionId
    assistant.status = payload?.status || ''
    assistant.answer = typeof payload?.text === 'string' ? payload.text : ''
    assistant.evidence = Array.isArray(payload?.evidence) ? payload.evidence : []
    assistant.citedRefs = Array.isArray(payload?.cited_refs) ? payload.cited_refs : []
  } catch (error) {
    assistant.error = errorText(error, 'supplyChain.workspace.assistant.askFailed')
    assistant.status = ''
    assistant.answer = ''
    assistant.evidence = []
    assistant.citedRefs = []
  } finally {
    assistant.loading = false
  }
}

function queryText(value) {
  if (Array.isArray(value)) return value[0] || ''
  return value === null || value === undefined ? '' : String(value)
}

const isEmbedded = computed(() => Boolean(
  props.embedded ||
  ['1', 'true', 'yes'].includes(queryText(route?.query?.embedded).trim().toLowerCase())
))

function hasNotificationContext() {
  return Boolean(
    queryText(route?.params?.notificationId) ||
    queryText(route?.query?.notification_id) ||
    queryText(route?.query?.notificationId) ||
    props.notificationId ||
    queryText(route?.params?.recipientId) ||
    queryText(route?.query?.recipient_id) ||
    queryText(route?.query?.recipientId) ||
    props.recipientId
  )
}

function resolveMode() {
  if (isEmbedded.value) return 'customer360'
  const routeMode = queryText(route?.query?.mode)
  if (visibleModes.includes(routeMode)) return routeMode
  if (routeMode === 'lead' && hasNotificationContext()) return 'lead'
  if (allModes.includes(props.initialMode)) return props.initialMode
  if (hasNotificationContext()) return 'lead'
  return 'library'
}

const activeMode = ref(resolveMode())

function normalizePage(page, role) {
  return {
    role: page?.role || role,
    page: Number(page?.page) || 1,
    page_size: Number(page?.page_size) || pageSize,
    total_items: Number(page?.total_items) || 0,
    total_customers: Number(page?.total_customers) || 0,
    has_more: Boolean(page?.has_more),
    items: Array.isArray(page?.items) ? page.items : []
  }
}

function normalizeProjection(payload, surface) {
  return {
    surface: payload?.surface || surface,
    status: payload?.status || '',
    task_status: payload?.task_status || 'none',
    coverage: payload?.coverage || 'keyword_structured_only',
    truncated: Boolean(payload?.truncated),
    buyer: normalizePage(payload?.buyer, 'buyer'),
    seller: normalizePage(payload?.seller, 'seller')
  }
}

function errorText(error, fallbackKey) {
  const status = error?.status || error?.response?.status
  const message = typeof error?.message === 'string' ? error.message.trim() : ''
  if (status === 403 || status === 401) return t('supplyChain.workspace.errors.permissionDenied')
  return message || t(fallbackKey)
}

function roleLabel(role) {
  if (role === 'buyer' || role === 'seller') return t(`supplyChain.workspace.roles.${role}`)
  return role || t('supplyChain.workspace.common.unset')
}

function sourceAccountLabel(accountId, accountName) {
  const name = readableAccountName(accountName, '')
  if (name) return name
  return t('supplyChain.workspace.common.unknownAccount')
}

function customerNameLabel(name) {
  return readableCustomerName(name, t('supplyChain.workspace.common.unknownCustomer'))
}

function evidenceAuthorLabel(evidence, sideName) {
  return readableAuthorName(evidence?.author_name, evidence?.author_id, sideName, t('supplyChain.workspace.common.unknownSpeaker'))
}

function evidenceTimeLabel(evidence) {
  return readableEvidenceTime(evidence?.occurred_at) || t('supplyChain.workspace.common.unset')
}

function evidenceSessionLabel(evidence, sideName) {
  return readableSessionLabel(evidence, sideName, t('supplyChain.workspace.common.session'))
}

function evidenceSummary(evidence, sideName) {
  const excerpt = truncateDisplayText(evidence?.excerpt, 60)
  const session = evidenceSessionLabel(evidence, sideName)
  if (excerpt && session) return `${excerpt} · ${session}`
  return excerpt || session || t('supplyChain.workspace.common.unknownMessage')
}

function evidenceMessageHubQuery(evidence) {
  const query = {}
  if (evidence?.source_account_id) query.account_id = evidence.source_account_id
  if (evidence?.session_id) query.conversation_id = evidence.session_id
  if (evidence?.author_id) query.sender_id = evidence.author_id
  return query
}

function statusLabel(status) {
  if (!status) return t('supplyChain.workspace.common.unset')
  const key = `supplyChain.workspace.status.${status}`
  const label = t(key)
  return label === key ? status : label
}

function leadStatusLabel(status) {
  const normalized = !status || status === 'unhandled' ? 'unprocessed' : status
  const key = `supplyChain.workspace.leadStatus.${normalized}`
  const label = t(key)
  return label === key ? normalized : label
}

function actionLabel(action) {
  const key = `supplyChain.workspace.actions.${action}`
  const label = t(key)
  return label === key ? action : label
}

function pushRoute(location) {
  Promise.resolve(router.push(location)).catch(() => {})
}

function sourceQuery(evidence) {
  const query = {}
  if (evidence?.source_account_id) query.account_id = evidence.source_account_id
  if (evidence?.session_id) query.session_id = evidence.session_id
  if (evidence?.message_id) query.message_id = evidence.message_id
  if (evidence?.author_id) query.author_id = evidence.author_id
  return query
}

function navigateCustomer(customerId, evidence) {
  if (!customerId) return
  const targetId = String(customerId)
  if (isEmbedded.value) {
    emit('open-customer', targetId)
    return
  }
  pushRoute({ path: '/customer360/list', query: { id: targetId, tab: 'supplyChain', ...sourceQuery(evidence) } })
}

function navigateCrmProfile(customerId, evidence) {
  if (!customerId) return
  pushRoute({
    path: `/crm/profile360/${encodeURIComponent(String(customerId))}`,
    query: { ...sourceQuery(evidence), profile_account: evidence?.source_account_id || undefined, source_account_id: evidence?.source_account_id || undefined }
  })
}

function navigateEvidence(customerId, evidence, destination) {
  if (!customerId || !evidence) return
  if (destination === 'messageHub') {
    pushRoute({ path: '/messageHub/list', query: evidenceMessageHubQuery(evidence) })
    return
  }
  pushRoute({
    path: '/customer360/list',
    query: { id: String(customerId), tab: 'communications', ...sourceQuery(evidence) }
  })
}

function navigateMessageHub(evidence) {
  pushRoute({ path: '/messageHub/list', query: evidence ? evidenceMessageHubQuery(evidence) : {} })
}

function firstLeadEvidence(sideEntry) {
  const sides = leadSides.value || []
  const ordered = sideEntry ? [sideEntry, ...sides.filter(entry => entry !== sideEntry)] : sides
  for (const side of ordered) {
    const evidence = (side.evidence || [])[0]
    if (evidence) return evidence
  }
  return null
}

function navigateLeadSource(evidence) {
  if (evidence?.source_account_id && evidence?.session_id) {
    navigateEvidence(leadLinksCustomerId.value, evidence, 'sourceHistory')
    return
  }
  navigateCustomer(leadLinksCustomerId.value)
}

function navigateLeadMessageHub(evidence) {
  navigateMessageHub(evidence)
}

function navigateSideConversation(customerId, evidence) {
  if (evidence?.source_account_id && evidence?.session_id) {
    pushRoute({ path: '/messageHub/list', query: evidenceMessageHubQuery(evidence) })
    return
  }
  if (customerId) {
    pushRoute({ path: '/customer360/list', query: { id: String(customerId), tab: 'communications' } })
  }
}

const libraryRole = ref('buyer')
const libraryFilters = reactive({
  buyer: { status: 'active', keyword: '', includeHistorical: false, page: 1 },
  seller: { status: 'active', keyword: '', includeHistorical: false, page: 1 }
})
const libraryData = ref(normalizeProjection({}, 'search'))
const libraryLoading = ref(false)
const libraryError = ref('')
const libraryLoaded = ref(false)
let libraryRequestVersion = 0
const libraryFilter = computed(() => libraryFilters[libraryRole.value])
const libraryPage = computed(() => libraryRole.value === 'buyer' ? libraryData.value.buyer : libraryData.value.seller)
const libraryItems = computed(() => libraryPage.value.items)
const libraryEvidenceExpanded = ref(new Set())
const libraryMatchesExpanded = ref(new Set())

function libraryRowKey(row) {
  return `${libraryRole.value}:${row?.item_id || row?.title || ''}`
}

function isLibraryEvidenceExpanded(row) {
  return libraryEvidenceExpanded.value.has(libraryRowKey(row))
}

function isLibraryMatchesExpanded(row) {
  return libraryMatchesExpanded.value.has(libraryRowKey(row))
}

function toggleLibraryEvidence(row) {
  const key = libraryRowKey(row)
  const next = new Set(libraryEvidenceExpanded.value)
  if (next.has(key)) next.delete(key)
  else next.add(key)
  libraryEvidenceExpanded.value = next
}

function toggleLibraryMatches(row) {
  const key = libraryRowKey(row)
  const next = new Set(libraryMatchesExpanded.value)
  if (next.has(key)) next.delete(key)
  else next.add(key)
  libraryMatchesExpanded.value = next
}

function libraryMatchSides(row, match) {
  const rowSide = {
    role: row?.role || libraryRole.value,
    customer_id: row?.customer_id || '',
    customer_name: row?.customer_name || '',
    source_account_id: row?.source_account_id || '',
    source_account_name: row?.source_account_name || '',
    title: row?.title || '',
    specification: row?.specification || '',
    price: row?.price || '',
    price_min: row?.price_min || '',
    price_max: row?.price_max || '',
    currency: row?.currency || '',
    unit: row?.unit || '',
    evidence: Array.isArray(row?.evidence) ? row.evidence : []
  }
  const counterpart = match?.counterpart || {}
  const counterpartSide = {
    ...counterpart,
    role: counterpart?.role || (rowSide.role === 'buyer' ? 'seller' : 'buyer'),
    evidence: Array.isArray(counterpart?.evidence) ? counterpart.evidence : []
  }
  return rowSide.role === 'buyer'
    ? { buyer: rowSide, seller: counterpartSide }
    : { buyer: counterpartSide, seller: rowSide }
}

function libraryMatchSideList(row, match) {
  const sides = libraryMatchSides(row, match)
  return [sides.buyer, sides.seller]
}

function sideSessionLabel(side) {
  return side?.role === 'buyer'
    ? t('supplyChain.workspace.common.buyerSession')
    : t('supplyChain.workspace.common.sellerSession')
}

async function loadLibrary() {
  const version = ++libraryRequestVersion
  libraryLoading.value = true
  libraryError.value = ''
  loadError.value = ''
  libraryEvidenceExpanded.value = new Set()
  libraryMatchesExpanded.value = new Set()
  const activeRole = libraryRole.value
  const activeFilter = libraryFilter.value
  const params = {
    role: activeRole,
    include_historical: activeFilter.includeHistorical,
    buyer_page: libraryFilters.buyer.page,
    buyer_page_size: pageSize,
    seller_page: libraryFilters.seller.page,
    seller_page_size: pageSize
  }
  if (activeFilter.status) params.status = activeFilter.status
  if (activeFilter.keyword.trim()) params.keyword = activeFilter.keyword.trim()
  try {
    const projection = normalizeProjection(await supplyChainApi.listSupplyChainItems(params), 'search')
    if (version !== libraryRequestVersion) return null
    libraryData.value = projection
    libraryFilters.buyer.page = projection.buyer.page
    libraryFilters.seller.page = projection.seller.page
    libraryLoaded.value = true
    return true
  } catch (error) {
    if (version !== libraryRequestVersion) return null
    const message = errorText(error, 'supplyChain.workspace.errors.loadFailed')
    libraryError.value = message
    libraryData.value = normalizeProjection({}, 'search')
    libraryLoaded.value = false
    ElMessage.error(message)
    return false
  } finally {
    if (version === libraryRequestVersion) libraryLoading.value = false
  }
}

function applyLibraryFilter() {
  libraryFilter.value.page = 1
  loadLibrary()
}

async function changeLibraryPage(delta) {
  const activeFilter = libraryFilter.value
  const previousPage = activeFilter.page
  const nextPage = previousPage + delta
  if (nextPage < 1) return
  if (delta > 0 && !libraryPage.value.has_more) return
  activeFilter.page = nextPage
  const result = await loadLibrary()
  if (result === false) activeFilter.page = previousPage
}

const incomingCustomerId = computed(() => String(
  props.customerId ||
  queryText(route?.query?.customer_id) ||
  queryText(route?.query?.customerId) ||
  queryText(route?.query?.id) ||
  ''
).trim())
const incomingSourceAccountId = computed(() => String(
  props.sourceAccountId ||
  queryText(route?.query?.source_account_id) ||
  queryText(route?.query?.account_id) ||
  ''
).trim())

const c360 = reactive({
  customerId: incomingCustomerId.value,
  includeHistorical: false,
  loading: false,
  error: '',
  loaded: false,
  data: normalizeProjection({}, 'customer360'),
  pages: { buyer: 1, seller: 1 }
})
const c360Restricted = computed(() => c360.data.status === 'restricted')
let c360LoadVersion = 0

function resetCustomer360View() {
  c360LoadVersion += 1
  c360.pages.buyer = 1
  c360.pages.seller = 1
  c360.loading = false
  c360.error = ''
  c360.loaded = false
  c360.data = normalizeProjection({}, 'customer360')
}

async function loadCustomer360Page() {
  const customerId = String(c360.customerId || '').trim()
  if (!customerId) {
    const message = t('supplyChain.workspace.errors.validationCustomer')
    c360.error = message
    c360.loading = false
    c360.loaded = false
    c360.data = normalizeProjection({}, 'customer360')
    return false
  }
  const version = ++c360LoadVersion
  c360.loading = true
  c360.error = ''
  loadError.value = ''
  const params = {
    customer_id: customerId,
    include_historical: c360.includeHistorical,
    buyer_page: c360.pages.buyer,
    buyer_page_size: pageSize,
    seller_page: c360.pages.seller,
    seller_page_size: pageSize
  }
  if (incomingSourceAccountId.value) params.account_id = incomingSourceAccountId.value
  try {
    const projection = normalizeProjection(await supplyChainApi.getSupplyChainCustomer360(params), 'customer360')
    if (version !== c360LoadVersion) return null
    c360.data = projection
    c360.pages.buyer = projection.buyer.page
    c360.pages.seller = projection.seller.page
    c360.loaded = true
    return true
  } catch (error) {
    if (version !== c360LoadVersion) return null
    const message = errorText(error, 'supplyChain.workspace.customer360.loadFailed')
    c360.error = message
    c360.data = normalizeProjection({}, 'customer360')
    c360.loaded = false
    ElMessage.error(message)
    return false
  } finally {
    if (version === c360LoadVersion) c360.loading = false
  }
}

function reloadCustomer360() {
  c360.pages.buyer = 1
  c360.pages.seller = 1
  loadCustomer360Page()
}

async function changeCustomer360Page(role, delta) {
  const page = c360.data[role]
  const previousPage = c360.pages[role]
  const nextPage = previousPage + delta
  if (nextPage < 1) return
  if (delta > 0 && !page.has_more) return
  c360.pages[role] = nextPage
  const result = await loadCustomer360Page()
  if (result === false) c360.pages[role] = previousPage
}

function routeSearchValue(...keys) {
  for (const key of keys) {
    const value = queryText(route?.query?.[key])
    if (value) return value
  }
  return ''
}

const searchFilters = reactive({
  keyword: routeSearchValue('keyword'),
  specification: routeSearchValue('specification'),
  price: routeSearchValue('price'),
  priceMin: routeSearchValue('price_min', 'priceMin'),
  priceMax: routeSearchValue('price_max', 'priceMax'),
  currency: routeSearchValue('currency'),
  unit: routeSearchValue('unit'),
  location: routeSearchValue('location'),
  validFrom: routeSearchValue('valid_from', 'validFrom'),
  validUntil: routeSearchValue('valid_until', 'validUntil'),
  role: routeSearchValue('role'),
  status: routeSearchValue('status') || 'active',
  includeHistorical: routeSearchValue('include_historical', 'includeHistorical') === 'true',
  pages: { buyer: 1, seller: 1 }
})
let appliedSearchFilters = null
let searchRequestVersion = 0
function snapshotSearchFilters() {
  return {
    keyword: searchFilters.keyword,
    specification: searchFilters.specification,
    price: searchFilters.price,
    priceMin: searchFilters.priceMin,
    priceMax: searchFilters.priceMax,
    currency: searchFilters.currency,
    unit: searchFilters.unit,
    location: searchFilters.location,
    validFrom: searchFilters.validFrom,
    validUntil: searchFilters.validUntil,
    role: searchFilters.role,
    status: searchFilters.status,
    includeHistorical: searchFilters.includeHistorical,
    pages: { buyer: searchFilters.pages.buyer, seller: searchFilters.pages.seller }
  }
}
const searchResult = ref(normalizeProjection({}, 'search'))
const searchLoading = ref(false)
const searchError = ref('')
const searchLoaded = ref(false)
const searchExpanded = ref(new Set())
const searchHitItems = computed(() => [
  ...searchResult.value.buyer.items.map(item => ({ ...item, role: item.role || 'buyer' })),
  ...searchResult.value.seller.items.map(item => ({ ...item, role: item.role || 'seller' }))
])

const searchCustomerGroups = computed(() => {
  const groups = new Map()
  for (const item of searchHitItems.value) {
    const customerId = String(item.customer_id || '')
    if (!groups.has(customerId)) {
      groups.set(customerId, { customerId, customerName: readableCustomerName(item.customer_name, ''), items: [] })
    }
    groups.get(customerId).items.push(item)
  }
  return Array.from(groups.values())
})

function searchParams() {
  const source = appliedSearchFilters || snapshotSearchFilters()
  const params = {
    search_mode: 'keyword_structured',
    page: source.pages.buyer,
    page_size: pageSize,
    include_historical: source.includeHistorical,
    buyer_page: source.pages.buyer,
    buyer_page_size: pageSize,
    seller_page: source.pages.seller,
    seller_page_size: pageSize
  }
  if (source.role) params.role = source.role
  if (source.status) params.status = source.status
  for (const [key, value] of Object.entries({
    keyword: source.keyword,
    specification: source.specification,
    price: source.price,
    price_min: source.priceMin,
    price_max: source.priceMax,
    currency: source.currency,
    unit: source.unit,
    location: source.location,
    valid_from: source.validFrom,
    valid_until: source.validUntil
  })) {
    const trimmed = String(value || '').trim()
    if (trimmed) params[key] = trimmed
  }
  return params
}

function coverageLabel(coverage) {
  const key = `supplyChain.workspace.search.coverage.${coverage}`
  const label = t(key)
  return label === key ? t('supplyChain.workspace.search.coverage.partial') : label
}

async function loadSearch() {
  const version = ++searchRequestVersion
  searchLoading.value = true
  searchError.value = ''
  loadError.value = ''
  try {
    const projection = normalizeProjection(await supplyChainApi.searchSupplyChain(searchParams()), 'search')
    if (version !== searchRequestVersion) return null
    searchResult.value = projection
    if (appliedSearchFilters) {
      appliedSearchFilters.pages.buyer = projection.buyer.page
      appliedSearchFilters.pages.seller = projection.seller.page
    }
    searchFilters.pages.buyer = projection.buyer.page
    searchFilters.pages.seller = projection.seller.page
    searchLoaded.value = true
    searchExpanded.value = new Set()
    return true
  } catch (error) {
    if (version !== searchRequestVersion) return null
    const message = errorText(error, 'supplyChain.workspace.errors.loadFailed')
    searchError.value = message
    ElMessage.error(message)
    return false
  } finally {
    if (version === searchRequestVersion) searchLoading.value = false
  }
}

function submitSearch() {
  searchFilters.pages.buyer = 1
  searchFilters.pages.seller = 1
  appliedSearchFilters = snapshotSearchFilters()
  loadSearch()
}

function resetSearch() {
  searchFilters.keyword = ''
  searchFilters.specification = ''
  searchFilters.price = ''
  searchFilters.priceMin = ''
  searchFilters.priceMax = ''
  searchFilters.currency = ''
  searchFilters.unit = ''
  searchFilters.location = ''
  searchFilters.validFrom = ''
  searchFilters.validUntil = ''
  searchFilters.role = ''
  searchFilters.status = 'active'
  searchFilters.includeHistorical = false
  searchFilters.pages.buyer = 1
  searchFilters.pages.seller = 1
  appliedSearchFilters = snapshotSearchFilters()
  loadSearch()
}

async function changeSearchPage(role, delta) {
  if (!appliedSearchFilters) appliedSearchFilters = snapshotSearchFilters()
  const previousPage = appliedSearchFilters.pages[role]
  const nextPage = previousPage + delta
  if (nextPage < 1) return
  if (delta > 0 && !searchResult.value[role].has_more) return
  appliedSearchFilters.pages[role] = nextPage
  searchFilters.pages[role] = nextPage
  const succeeded = await loadSearch()
  if (!succeeded) {
    appliedSearchFilters.pages[role] = previousPage
    searchFilters.pages[role] = previousPage
  }
}

function toggleSearchGroup(customerId) {
  const next = new Set(searchExpanded.value)
  if (next.has(customerId)) next.delete(customerId)
  else next.add(customerId)
  searchExpanded.value = next
}

function isSearchExpanded(customerId) {
  return searchExpanded.value.has(customerId)
}

const routeChatSessionQuery = () => queryText(route?.query?.session_id) || queryText(route?.query?.conversation_id) || ''
const routeChatMessageQuery = () => queryText(route?.query?.message_id) || ''
const routeChatCustomerQuery = () => queryText(route?.query?.customer_id) || queryText(route?.query?.customerId) || ''
const routeChatRoleQuery = () => {
  const value = queryText(route?.query?.role)
  return value === 'buyer' || value === 'seller' ? value : ''
}
const chatFilters = reactive({
  sessionId: routeChatSessionQuery(),
  messageId: routeChatMessageQuery(),
  customerId: routeChatCustomerQuery(),
  role: routeChatRoleQuery(),
  buyerPage: 1,
  sellerPage: 1
})
const chatResult = ref(normalizeProjection({}, 'chat'))
const chatLoading = ref(false)
const chatError = ref('')
const chatLoaded = ref(false)
const chatExpanded = ref(new Set())
let chatRequestVersion = 0

async function loadChat() {
  const sessionId = chatFilters.sessionId.trim()
  const messageId = chatFilters.messageId.trim()
  const customerId = String(chatFilters.customerId || '').trim()
  const hasPair = Boolean(sessionId && messageId)
  if (!hasPair && !customerId && (sessionId || messageId)) {
    chatError.value = t('supplyChain.workspace.errors.validationChatPair')
    chatResult.value = normalizeProjection({}, 'chat')
    chatLoaded.value = false
    chatExpanded.value = new Set()
    return
  }
  const version = ++chatRequestVersion
  chatLoading.value = true
  chatError.value = ''
  loadError.value = ''
  const params = {}
  if (hasPair) {
    params.session_id = sessionId
    params.message_id = messageId
  } else if (customerId) {
    params.customer_id = customerId
  }
  if (chatFilters.role) params.role = chatFilters.role
  if (chatFilters.buyerPage > 1) params.buyer_page = chatFilters.buyerPage
  if (chatFilters.sellerPage > 1) params.seller_page = chatFilters.sellerPage
  try {
    const projection = normalizeProjection(await supplyChainApi.getSupplyChainChat(params), 'chat')
    if (version !== chatRequestVersion) return null
    chatResult.value = projection
    chatFilters.buyerPage = projection.buyer.page
    chatFilters.sellerPage = projection.seller.page
    chatLoaded.value = true
    chatExpanded.value = new Set()
    return true
  } catch (error) {
    if (version !== chatRequestVersion) return null
    const message = errorText(error, 'supplyChain.workspace.errors.loadFailed')
    chatError.value = message
    ElMessage.error(message)
    return false
  } finally {
    if (version === chatRequestVersion) chatLoading.value = false
  }
}

function submitChatLoad() {
  chatFilters.buyerPage = 1
  chatFilters.sellerPage = 1
  return loadChat()
}

async function changeChatPage(role, delta) {
  const key = role === 'buyer' ? 'buyerPage' : 'sellerPage'
  const previousPage = chatFilters[key]
  const nextPage = previousPage + delta
  if (nextPage < 1) return
  if (delta > 0 && !chatResult.value[role].has_more) return
  chatFilters[key] = nextPage
  const succeeded = await loadChat()
  if (succeeded === false) chatFilters[key] = previousPage
}

const chatGroups = computed(() => {
  const groups = new Map()
  const append = (item, role) => {
    const evidenceList = Array.isArray(item.evidence) && item.evidence.length ? item.evidence : [null]
    for (const evidence of evidenceList) {
      const key = evidence
        ? `${evidence.source_account_id}|${evidence.session_id}|${evidence.message_id}|${evidence.author_id}`
        : `item:${item.item_id}`
      if (!groups.has(key)) groups.set(key, { key, evidence, items: [] })
      groups.get(key).items.push({ ...item, role: item.role || role })
    }
  }
  for (const role of ['buyer', 'seller']) {
    for (const item of chatResult.value[role].items) append(item, role)
  }
  return Array.from(groups.values())
})

function toggleChatGroup(key) {
  const next = new Set(chatExpanded.value)
  if (next.has(key)) next.delete(key)
  else next.add(key)
  chatExpanded.value = next
}

function isChatExpanded(key) {
  return chatExpanded.value.has(key)
}

function normalizeLeadSide(side) {
  if (!side || typeof side !== 'object') return null
  const sources = Array.isArray(side.sources) ? side.sources.map(source => ({
    session_id: source?.session_id || '',
    message_id: source?.message_id || '',
    excerpt: source?.excerpt || '',
    source_id: source?.source_id || source?.evidence_id || '',
    evidence_id: source?.evidence_id || '',
    source_account_id: source?.source_account_id || side.account_id || '',
    author_id: source?.author_id || '',
    author_name: source?.author_name || '',
    occurred_at: source?.occurred_at || ''
  })) : []
  return {
    customer_id: side.customer_id || '',
    customer_name: side.customer_name || '',
    channel: side.channel || '',
    account_id: side.account_id || '',
    account_name: side.account_name || '',
    role: side.role || '',
    item_id: side.item_id || '',
    item_name: side.item_name || '',
    specification: side.specification || '',
    price: side.price || '',
    time_location: side.time_location || '',
    sources
  }
}

function normalizeLeadState(value) {
  const state = typeof value === 'string' ? value.trim() : ''
  if (!state || state === 'unhandled' || state === 'unprocessed') return 'unprocessed'
  return state
}

function normalizeLeadTimelineReason(action, reason) {
  const raw = typeof reason === 'string' ? reason.trim() : ''
  if (!raw || raw === action) return ''
  if (['read', 'opened', 'source_clicked', 'evidence_accessed'].includes(action)) return ''
  return raw
}

function normalizeLeadTimeline(payload) {
  if (!Array.isArray(payload)) return []
  return payload
    .filter(entry => entry && typeof entry === 'object' && typeof entry.action === 'string' && entry.action)
    .map((entry, index) => {
      const action = entry.action
      return {
        id: typeof entry.id === 'string' && entry.id ? entry.id : `lead-history-${index + 1}`,
        action,
        before: normalizeLeadState(entry.before_state),
        after: normalizeLeadState(entry.after_state),
        reason: normalizeLeadTimelineReason(action, entry.reason),
        time: entry.occurred_at || entry.created_at || ''
      }
    })
}

function normalizeLeadDetail(payload) {
  const kind = typeof payload?.kind === 'string' ? payload.kind : ''
  const buyer = kind === 'full' ? normalizeLeadSide(payload?.buyer) : null
  const seller = kind === 'full' ? normalizeLeadSide(payload?.seller) : null
  return {
    tenant_id: payload?.tenant_id ?? null,
    event_id: payload?.event_id || '',
    recipient_id: payload?.recipient_id !== undefined && payload?.recipient_id !== null ? String(payload.recipient_id) : '',
    kind,
    task: typeof payload?.task === 'string' ? payload.task : '',
    buyer,
    seller,
    match_exists: typeof payload?.match_exists === 'boolean' ? payload.match_exists : null,
    match_count: Number.isFinite(Number(payload?.match_count)) && payload?.match_count !== null && payload?.match_count !== undefined
      ? Number(payload.match_count)
      : null,
    employee_state: normalizeLeadState(payload?.employee_state),
    notification_read: payload?.notification_read === true,
    timeline: normalizeLeadTimeline(payload?.timeline)
  }
}

const lead = reactive({
  notificationId: props.notificationId || queryText(route?.params?.notificationId) || queryText(route?.params?.notification_id) || queryText(route?.query?.notification_id),
  recipientId: props.recipientId || queryText(route?.params?.recipientId) || queryText(route?.params?.recipient_id) || queryText(route?.query?.recipient_id) || queryText(route?.query?.recipientId),
  customerId: props.customerId || queryText(route?.query?.customer_id) || queryText(route?.query?.customerId),
  loading: false,
  error: '',
  loaded: false,
  detail: {
    tenant_id: null,
    event_id: '',
    recipient_id: '',
    kind: '',
    task: '',
    buyer: null,
    seller: null,
    match_exists: null,
    match_count: null,
    employee_state: 'unprocessed',
    notification_read: false,
    timeline: []
  },
  status: 'unprocessed',
  notificationRead: false,
  openedRecorded: false,
  timeline: []
})
const leadRestricted = computed(() => lead.detail.kind !== 'full' || !lead.detail.buyer || !lead.detail.seller)
const leadSides = computed(() => {
  if (leadRestricted.value) return []
  return [
    { key: 'buyer', side: lead.detail.buyer, title: t('supplyChain.workspace.lead.buyerSide') },
    { key: 'seller', side: lead.detail.seller, title: t('supplyChain.workspace.lead.sellerSide') }
  ]
})
const leadLinksCustomerId = computed(() => String(
  lead.customerId || lead.detail.buyer?.customer_id || lead.detail.seller?.customer_id || ''
).trim())
const leadSafeTaskText = computed(() => lead.detail.task || t('supplyChain.workspace.lead.safeTaskDefault'))
const leadMatchStatusText = computed(() => {
  if (lead.detail.match_exists === false) return t('supplyChain.workspace.lead.noMatches')
  if (lead.detail.match_count !== null) {
    return t('supplyChain.workspace.lead.matchCount', { count: lead.detail.match_count })
  }
  if (lead.detail.match_exists === true) return t('supplyChain.workspace.lead.matchExists')
  return t('supplyChain.workspace.lead.matchUnknown')
})
const dispositionLoading = ref('')
const dismissDialog = reactive({ visible: false, saving: false, reason: '' })
let timelineSequence = 0

function appendTimeline(action, before, after, reason = '', response = null) {
  timelineSequence += 1
  const result = response && typeof response === 'object' ? response : {}
  const resolvedAction = typeof result.action === 'string' && result.action ? result.action : action
  lead.timeline.push({
    id: result.id || timelineSequence,
    action: resolvedAction,
    before: typeof result.before_state === 'string' && result.before_state ? result.before_state : before,
    after: typeof result.after_state === 'string' && result.after_state ? result.after_state : after,
    reason: normalizeLeadTimelineReason(resolvedAction, typeof result.reason === 'string' && result.reason ? result.reason : reason),
    time: result.occurred_at || result.created_at || new Date().toISOString()
  })
}

function leadActionContextValid() {
  return Boolean(String(lead.notificationId || '').trim() && String(lead.recipientId || '').trim())
}

async function recordLeadOpened(notificationId) {
  const currentStatus = lead.status
  try {
    const response = await supplyChainApi.openSupplyChainLead(notificationId, {
      customer_id: String(lead.customerId).trim(),
      before_state: currentStatus,
      after_state: currentStatus,
      reason: 'opened'
    })
    lead.openedRecorded = true
    const exists = lead.timeline.some(entry => entry.action === 'opened')
    if (!exists) appendTimeline('opened', currentStatus, currentStatus, '', response)
    ElMessage.success(t('supplyChain.workspace.actions.openSuccess'))
    return true
  } catch (error) {
    lead.error = errorText(error, 'supplyChain.workspace.errors.operationFailed')
    ElMessage.error(lead.error)
    return false
  }
}

async function loadLeadContext({ recordOpen = false } = {}) {
  const notificationId = String(lead.notificationId || '').trim()
  const recipientId = String(lead.recipientId || '').trim()
  const customerId = String(lead.customerId || '').trim()
  lead.notificationId = notificationId
  lead.recipientId = recipientId
  lead.customerId = customerId
  if (!notificationId || !recipientId) {
    lead.error = t('supplyChain.workspace.errors.validationContext')
    ElMessage.warning(lead.error)
    return false
  }
  if (recordOpen && lead.loaded && !lead.openedRecorded && lead.detail.kind === 'full' && String(lead.customerId || '').trim()) {
    return recordLeadOpened(notificationId)
  }
  lead.loading = true
  lead.error = ''
  let payload
  try {
    payload = await supplyChainApi.getSupplyChainNotificationDetail(notificationId, recipientId)
  } catch (error) {
    const status = error?.status || error?.response?.status
    if (status === 403) {
      lead.detail = normalizeLeadDetail({ kind: 'safe_task', task: t('supplyChain.workspace.lead.safeTaskDefault') })
      lead.loaded = true
      lead.loading = false
      return false
    }
    lead.error = errorText(error, status === 404 ? 'supplyChain.workspace.lead.notFound' : 'supplyChain.workspace.lead.loadFailed')
    lead.loaded = false
    lead.loading = false
    ElMessage.error(lead.error)
    return false
  }
  const detail = normalizeLeadDetail(payload)
  lead.detail = detail
  lead.status = normalizeLeadState(detail.employee_state)
  lead.notificationRead = detail.notification_read === true
  lead.timeline = detail.timeline.map(entry => ({ ...entry }))
  lead.loaded = true
  if (!lead.customerId) {
    lead.customerId = detail.kind === 'full' ? (detail.buyer?.customer_id || detail.seller?.customer_id || '') : ''
  }
  if (recordOpen && !lead.openedRecorded && detail.kind === 'full' && String(lead.customerId || '').trim()) {
    await recordLeadOpened(notificationId)
  }
  lead.loading = false
  return true
}

async function markNotificationRead() {
  if (!leadActionContextValid() || !lead.loaded) {
    ElMessage.warning(t('supplyChain.workspace.errors.validationContext'))
    return
  }
  try {
    const response = await supplyChainApi.markSupplyChainNotificationRead(lead.notificationId, {
      before_state: lead.status,
      after_state: lead.status,
      reason: 'read'
    })
    lead.notificationRead = true
    appendTimeline('read', lead.status, lead.status, '', response)
    ElMessage.success(t('supplyChain.workspace.actions.readSuccess'))
  } catch (error) {
    const message = errorText(error, 'supplyChain.workspace.errors.operationFailed')
    lead.error = message
    ElMessage.error(message)
  }
}

async function onSourceClick(evidence, customerId, destination) {
  const targetCustomerId = String(customerId || lead.customerId || '').trim()
  if (!leadActionContextValid() || !lead.loaded || leadRestricted.value) {
    ElMessage.warning(t('supplyChain.workspace.errors.validationContext'))
    return
  }
  try {
    const response = await supplyChainApi.clickSupplyChainSource(lead.notificationId, {
      customer_id: targetCustomerId,
      evidence_id: evidence?.evidence_id || '',
      session_id: evidence?.session_id || '',
      message_id: evidence?.message_id || '',
      before_state: lead.status,
      after_state: lead.status,
      reason: 'source_clicked'
    })
    appendTimeline('source_clicked', lead.status, lead.status, '', response)
    ElMessage.success(t('supplyChain.workspace.actions.sourceSuccess'))
    if (evidence?.evidence_id) {
      await supplyChainApi.recordSupplyChainEmployeeAction(lead.notificationId, {
        action: 'evidence_accessed',
        customer_id: targetCustomerId,
        evidence_id: evidence.evidence_id,
        before_state: lead.status,
        after_state: lead.status,
        reason: t('supplyChain.workspace.actions.evidenceReason')
      }).catch(() => null)
    }
  } catch (error) {
    ElMessage.error(errorText(error, 'supplyChain.workspace.errors.operationFailed'))
    return
  }
  navigateEvidence(targetCustomerId, evidence, destination)
}

function requestDisposition(action) {
  if (!leadActionContextValid() || !String(lead.customerId || '').trim()) {
    ElMessage.warning(t('supplyChain.workspace.errors.validationContext'))
    return
  }
  if (!['claimed', 'qualified', 'contacted', 'dismissed', 'resolved', 'reopened'].includes(action)) {
    ElMessage.warning(t('supplyChain.workspace.errors.operationFailed'))
    return
  }
  if (action === 'dismissed') {
    dismissDialog.visible = true
    dismissDialog.reason = ''
    return
  }
  submitDisposition(action, '')
}

async function submitDisposition(action, reason) {
  if (!leadActionContextValid() || !String(lead.customerId || '').trim()) {
    ElMessage.warning(t('supplyChain.workspace.errors.validationContext'))
    return false
  }
  if (action === 'dismissed' && !String(reason || '').trim()) {
    ElMessage.warning(t('supplyChain.workspace.actions.reasonRequired'))
    return false
  }
  const before = lead.status
  const after = action
  dispositionLoading.value = action
  try {
    const response = await supplyChainApi.recordSupplyChainEmployeeAction(lead.notificationId, {
      action,
      customer_id: String(lead.customerId).trim(),
      evidence_id: '',
      before_state: before,
      after_state: after,
      reason: String(reason || '').trim()
    })
    const nextState = typeof response?.after_state === 'string' && response.after_state ? response.after_state : after
    lead.status = nextState
    appendTimeline(action, before, nextState, String(reason || '').trim(), response)
    ElMessage.success(t('supplyChain.workspace.actions.actionSuccess'))
    return true
  } catch (error) {
    const message = errorText(error, 'supplyChain.workspace.lead.submitFailed')
    lead.error = message
    ElMessage.error(message)
    return false
  } finally {
    dispositionLoading.value = ''
  }
}

async function submitDismiss() {
  const reason = dismissDialog.reason.trim()
  if (!reason) {
    ElMessage.warning(t('supplyChain.workspace.actions.reasonRequired'))
    return
  }
  dismissDialog.saving = true
  const succeeded = await submitDisposition('dismissed', reason)
  dismissDialog.saving = false
  if (succeeded) {
    dismissDialog.visible = false
    dismissDialog.reason = ''
  }
}

function ensureModeLoaded(mode) {
  if (mode === 'library') {
    if (!libraryLoaded.value) loadLibrary()
    return
  }
  if (mode === 'customer360') {
    if (c360.customerId && !c360.loaded) loadCustomer360Page()
    return
  }
  if (mode === 'search') {
    if (!searchLoaded.value) {
      if (!appliedSearchFilters) appliedSearchFilters = snapshotSearchFilters()
      loadSearch()
    }
    return
  }
  if (mode === 'chat') {
    if (!chatLoaded.value) loadChat()
    return
  }
  if (mode === 'lead') {
    if (!lead.loaded && String(lead.notificationId || '').trim() && String(lead.recipientId || '').trim()) {
      loadLeadContext()
    }
  }
}

function syncModeQuery(mode) {
  if (isEmbedded.value) return
  if (queryText(route?.query?.mode) === mode) return
  const query = { ...(route?.query || {}), mode }
  for (const key of ['session_id', 'conversation_id', 'message_id', 'customer_id', 'source_account_id', 'notification_id', 'recipient_id']) {
    if (key === 'customer_id' && (mode === 'customer360' || mode === 'chat')) continue
    if (key === 'source_account_id' && mode === 'customer360') continue
    if ((key === 'session_id' || key === 'message_id') && mode === 'chat') continue
    delete query[key]
  }
  if (mode !== 'search') {
    for (const key of ['keyword', 'specification', 'price', 'price_min', 'price_max', 'currency', 'unit', 'location', 'valid_from', 'valid_until', 'status', 'include_historical']) {
      delete query[key]
    }
  }
  const navigate = typeof router?.replace === 'function'
    ? router.replace.bind(router)
    : router?.push?.bind(router)
  if (!navigate) return
  Promise.resolve(navigate({ path: route?.path || '/supplyChain/workspace', query, hash: route?.hash })).catch(() => {})
}

function switchMode(mode) {
  if (isEmbedded.value || !visibleModes.includes(mode)) return
  activeMode.value = mode
  loadError.value = ''
  syncModeQuery(mode)
  ensureModeLoaded(mode)
}

function syncLeadContextFromRoute() {
  const notificationId = props.notificationId || queryText(route?.params?.notificationId) || queryText(route?.query?.notification_id) || queryText(route?.query?.notificationId)
  const recipientId = props.recipientId || queryText(route?.params?.recipientId) || queryText(route?.query?.recipient_id) || queryText(route?.query?.recipientId)
  const customerId = props.customerId || queryText(route?.query?.customer_id) || queryText(route?.query?.customerId)
  const changed = lead.notificationId !== notificationId || lead.recipientId !== recipientId || (customerId && lead.customerId !== customerId)
  if (!changed) return false
  lead.notificationId = notificationId
  lead.recipientId = recipientId
  if (customerId) lead.customerId = customerId
  return true
}

watch([incomingCustomerId, incomingSourceAccountId], ([nextCustomerId, nextSourceAccountId], [previousCustomerId, previousSourceAccountId]) => {
  const customerChanged = nextCustomerId !== previousCustomerId
  const sourceChanged = nextSourceAccountId !== previousSourceAccountId
  if (!customerChanged && !sourceChanged) return
  if (customerChanged) c360.customerId = nextCustomerId
  resetCustomer360View()
  if (activeMode.value === 'customer360' && nextCustomerId) loadCustomer360Page()
})

watch(
  () => [queryText(route?.query?.mode), routeChatSessionQuery(), routeChatMessageQuery(), routeChatCustomerQuery(), routeChatRoleQuery()],
  ([mode, sessionId, messageId, customerId, role]) => {
    if (mode !== 'chat' && activeMode.value !== 'chat') return
    if (chatFilters.sessionId === sessionId && chatFilters.messageId === messageId && chatFilters.customerId === customerId && chatFilters.role === role) return
    chatFilters.sessionId = sessionId
    chatFilters.messageId = messageId
    chatFilters.customerId = customerId
    chatFilters.role = role
    chatFilters.buyerPage = 1
    chatFilters.sellerPage = 1
    if ((mode === 'chat' || activeMode.value === 'chat') && !isEmbedded.value) loadChat()
  }
)

watch(isEmbedded, (embedded) => {
  if (!embedded) return
  if (activeMode.value !== 'customer360') {
    activeMode.value = 'customer360'
    loadError.value = ''
  }
  ensureModeLoaded('customer360')
})

watch(
  () => [
    queryText(route?.query?.mode),
    queryText(route?.params?.notificationId),
    queryText(route?.params?.recipientId),
    queryText(route?.query?.notification_id),
    queryText(route?.query?.notificationId),
    queryText(route?.query?.recipient_id),
    queryText(route?.query?.recipientId)
  ],
  () => {
    if (isEmbedded.value) {
      if (activeMode.value !== 'customer360') activeMode.value = 'customer360'
      return
    }
    const nextMode = resolveMode()
    if (nextMode !== activeMode.value) {
      activeMode.value = nextMode
      loadError.value = ''
      if (nextMode === 'search' && queryText(route?.query?.mode) === 'search') {
        Object.assign(searchFilters, routeSearchFiltersSnapshot(), { pages: { buyer: 1, seller: 1 } })
        appliedSearchFilters = snapshotSearchFilters()
        loadSearch()
      } else {
        ensureModeLoaded(nextMode)
      }
    }
    if (nextMode === 'lead' && syncLeadContextFromRoute() && !lead.loading) {
      if (String(lead.notificationId || '').trim() && String(lead.recipientId || '').trim()) loadLeadContext()
    }
  }
)

function routeSearchFiltersSnapshot() {
  return {
    keyword: routeSearchValue('keyword'),
    specification: routeSearchValue('specification'),
    price: routeSearchValue('price'),
    priceMin: routeSearchValue('price_min', 'priceMin'),
    priceMax: routeSearchValue('price_max', 'priceMax'),
    currency: routeSearchValue('currency'),
    unit: routeSearchValue('unit'),
    location: routeSearchValue('location'),
    validFrom: routeSearchValue('valid_from', 'validFrom'),
    validUntil: routeSearchValue('valid_until', 'validUntil'),
    role: routeSearchValue('role'),
    status: routeSearchValue('status') || 'active',
    includeHistorical: routeSearchValue('include_historical', 'includeHistorical') === 'true'
  }
}

watch(
  () => Object.values(routeSearchFiltersSnapshot()).join('\u0000'),
  () => {
    if (isEmbedded.value) return
    if (queryText(route?.query?.mode) !== 'search' && activeMode.value !== 'search') return
    const next = routeSearchFiltersSnapshot()
    const changed = Object.entries(next).some(([key, value]) => String(searchFilters[key] ?? '') !== String(value ?? ''))
    if (!changed) return
    Object.assign(searchFilters, next, { pages: { buyer: 1, seller: 1 } })
    appliedSearchFilters = snapshotSearchFilters()
    if (queryText(route?.query?.mode) === 'search' || activeMode.value === 'search') loadSearch()
  }
)

onMounted(() => {
  if (isEmbedded.value) activeMode.value = 'customer360'
  ensureModeLoaded(activeMode.value)
})
</script>

<style scoped>
.supply-chain-workspace-page {
  padding: 16px;
  min-width: 0;
}

.supply-chain-workspace-page.is-embedded {
  padding: 0;
}

.page-head {
  display: flex;
  flex-wrap: wrap;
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

.mode-switch {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.section-gap {
  margin-bottom: 16px;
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

.filter-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
  margin-bottom: 12px;
}

.list-summary,
.search-summary,
.lead-toolbar,
.lead-links,
.pager-row,
.disposition-row,
.link-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
}

.list-summary,
.search-summary,
.lead-toolbar,
.lead-links {
  margin-bottom: 12px;
  font-size: 13px;
}

.pager-row {
  margin-top: 12px;
}

.dual-lists {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 16px;
}

.role-list {
  min-width: 0;
}

.list-header,
.group-head,
.item-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.group-card,
.item-card,
.dismiss-panel {
  padding: 12px;
  margin-bottom: 12px;
  border: 1px solid #ebeef5;
  border-radius: 6px;
  overflow-wrap: anywhere;
}

.group-head {
  align-items: flex-start;
}

.group-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.group-body {
  margin-top: 12px;
}

.item-head {
  justify-content: flex-start;
  margin-bottom: 6px;
}

.muted {
  color: #909399;
  font-size: 12px;
  line-height: 1.5;
}

.detail-block {
  margin-top: 8px;
  font-size: 13px;
}

.detail-label {
  color: #606266;
}

.evidence-line,
.match-line {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  margin-top: 4px;
  font-size: 13px;
}

.match-count {
  margin-bottom: 4px;
  font-size: 12px;
  color: #606266;
}

.collapsible-cell {
  display: grid;
  gap: 4px;
}

.evidence-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}

.library-match-card {
  margin-top: 8px;
  padding: 8px;
  border: 1px solid #ebeef5;
  border-radius: 6px;
  background: #fafafa;
}

.match-party {
  margin-top: 8px;
}

.match-party:first-child {
  margin-top: 0;
}

.match-party-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  font-size: 12px;
}

.session-link {
  justify-content: flex-start;
  max-width: 100%;
  white-space: normal;
  text-align: left;
}

.empty-text {
  padding: 16px 0;
  color: #909399;
  text-align: center;
  font-size: 13px;
}

.assistant-result {
  margin-top: 4px;
  padding: 12px 14px;
  border: 1px solid #e4e7ed;
  border-radius: 8px;
  background: #f8fafc;
}

.assistant-result-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
  margin-bottom: 8px;
}

.assistant-answer-body {
  display: grid;
  gap: 6px;
}

.assistant-answer-line {
  margin: 0;
  color: #303133;
  font-size: 14px;
  line-height: 1.7;
  overflow-wrap: anywhere;
}

.assistant-answer-line.is-list {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding-left: 2px;
}

.assistant-answer-bullet {
  color: #409eff;
  font-weight: 700;
  line-height: 1.7;
}

.assistant-empty-hint {
  line-height: 1.6;
}

.assistant-evidence-section {
  margin-top: 14px;
}

.assistant-section-head {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 8px;
}

.assistant-evidence-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(320px, 1fr));
  gap: 10px;
}

.assistant-evidence-card {
  display: grid;
  align-content: start;
  gap: 8px;
  min-width: 0;
  padding: 12px;
  border: 1px solid #e4e7ed;
  border-radius: 8px;
  background: #ffffff;
  font-size: 13px;
  overflow-wrap: anywhere;
}

.assistant-evidence-card.is-cited {
  border-color: #f3d19e;
  box-shadow: inset 3px 0 0 #e6a23c;
}

.assistant-evidence-card-head {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px;
}

.assistant-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.assistant-evidence-title {
  color: #303133;
  font-size: 14px;
  font-weight: 600;
  line-height: 1.5;
}

.assistant-evidence-customer {
  color: #606266;
  line-height: 1.5;
}

.assistant-fields {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(120px, 1fr));
  gap: 6px 12px;
  margin: 0;
  padding: 8px 10px;
  border-radius: 6px;
  background: #f5f7fa;
}

.assistant-field {
  min-width: 0;
}

.assistant-field.is-wide {
  grid-column: 1 / -1;
}

.assistant-field dt {
  margin: 0 0 2px;
  color: #909399;
  font-size: 12px;
}

.assistant-field dd {
  margin: 0;
  color: #303133;
  line-height: 1.55;
  white-space: pre-wrap;
}

.assistant-counterpart {
  display: grid;
  gap: 6px;
  padding: 10px;
  border: 1px dashed #c0c4cc;
  border-radius: 6px;
  background: #fafcff;
}

.assistant-counterpart-title {
  color: #409eff;
  font-size: 12px;
  font-weight: 600;
}

.assistant-counterpart-name {
  color: #303133;
  font-weight: 600;
}

.assistant-excerpt {
  padding: 8px 10px;
  border-left: 3px solid #c0c4cc;
  border-radius: 0 6px 6px 0;
  background: #fafafa;
}

.assistant-section-label {
  margin-bottom: 4px;
  color: #909399;
  font-size: 12px;
}

.assistant-source-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 12px;
}

.assistant-evidence-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
  padding-top: 2px;
}

@media (max-width: 900px) {
  .dual-lists {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
