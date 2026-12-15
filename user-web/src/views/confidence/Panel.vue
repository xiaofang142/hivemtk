<template>
  <div class="confidence-panel">
    <el-card class="header-card">
      <div class="header-content">
        <h2>{{ $t('置信度运营面板') }}</h2>
        <p class="subtitle">
          {{ $t('查看置信度信号聚合分布、动态阈值策略、转人工规则') }}
        </p>
      </div>
    </el-card>

    <div class="stats-row">
      <el-card
        v-for="metric in signalMetrics"
        :key="metric.key"
      >
        <div class="stat-item">
          <div class="stat-label">
            {{ metric.label }}
          </div>
          <div class="stat-value">
            {{ metric.count ?? '-' }}
          </div>
        </div>
      </el-card>
    </div>

    <el-tabs
      v-model="activeTab"
      class="content-tabs"
    >
      <el-tab-pane
        :label="$t('置信度信号')"
        name="signals"
      >
        <el-card>
          <template #header>
            <div class="card-header">
              <span>{{ $t('置信度信号') }}</span>
              <div>
                <el-input
                  v-model="signalSearch"
                  :placeholder="$t('搜索 session_id')"
                  clearable
                  style="width: 200px"
                  @change="applySignalSearch"
                  @keyup.enter="applySignalSearch"
                />
                <el-button
                  style="margin-left: 10px"
                  :loading="signalsLoading"
                  @click="refreshSignals"
                >
                  <el-icon><Refresh /></el-icon>
                  {{ $t('刷新') }}
                </el-button>
              </div>
            </div>
          </template>
          <el-table
            v-loading="signalsLoading"
            :data="signals"
            :empty-text="signalsFailed ? $t('加载失败') : $t('暂无数据')"
            stripe
          >
            <el-table-column
              prop="id"
              label="ID"
              width="80"
            />
            <el-table-column
              prop="session_id"
              :label="panelText('session')"
              width="160"
            />
            <el-table-column
              prop="intent_conf"
              :label="panelText('intent_conf')"
              width="100"
            >
              <template #default="{ row }">
                <el-tag :type="confTagType(row.intent_conf)">
                  {{ formatScore(row.intent_conf) }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column
              v-for="field in ['entity_comp', 'ctx_relev', 'rag_qual', 'llm_entropy']"
              :key="field"
              :prop="field"
              :label="panelText(field)"
              width="100"
            >
              <template #default="{ row }">
                {{ formatScore(row[field]) }}
              </template>
            </el-table-column>
            <el-table-column
              prop="aggregated_conf"
              :label="panelText('aggregated_conf')"
              width="110"
            >
              <template #default="{ row }">
                <el-tag
                  :type="confTagType(row.aggregated_conf)"
                  effect="dark"
                >
                  {{ formatScore(row.aggregated_conf) }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column
              prop="dynamic_threshold"
              :label="panelText('dynamic_threshold')"
              width="100"
            >
              <template #default="{ row }">
                {{ formatScore(row.dynamic_threshold) }}
              </template>
            </el-table-column>
            <el-table-column
              prop="decision_band"
              :label="panelText('decision')"
              width="100"
            >
              <template #default="{ row }">
                <el-tag :type="decisionTagType(row.decision_band)">
                  {{ decisionLabel(row.decision_band) }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column
              prop="created_at"
              :label="panelText('calculated')"
              min-width="190"
            >
              <template #default="{ row }">
                {{ fmtTime(row.created_at, timeFormat) }}
              </template>
            </el-table-column>
          </el-table>

          <el-pagination
            :current-page="signalPage"
            :page-size="signalPageSize"
            :total="signalTotal"
            :page-sizes="[20, 50, 100]"
            layout="total, sizes, prev, pager, next"
            style="margin-top: 16px; text-align: right"
            @update:current-page="loadSignals($event)"
            @update:page-size="loadSignals(1, $event)"
          />
        </el-card>
      </el-tab-pane>

      <el-tab-pane
        :label="panelText('calibration')"
        name="calibrations"
      >
        <el-card>
          <template #header>
            <div class="card-header">
              <span>{{ panelText('recentFits') }}</span>
              <el-button
                :loading="calibrationsLoading"
                @click="loadCalibrations"
              >
                <el-icon><Refresh /></el-icon>
                {{ $t('刷新') }}
              </el-button>
            </div>
          </template>
          <el-table
            v-loading="calibrationsLoading"
            :data="calibrations"
            :empty-text="calibrationsFailed ? $t('加载失败') : $t('暂无数据')"
            stripe
          >
            <el-table-column
              prop="id"
              label="ID"
              width="80"
            />
            <el-table-column
              prop="signal_type"
              :label="panelText('signalType')"
              width="160"
            />
            <el-table-column
              prop="method"
              :label="panelText('method')"
              min-width="180"
            />
            <el-table-column
              prop="temperature"
              :label="panelText('temperature')"
              width="120"
            >
              <template #default="{ row }">
                {{ formatScore(row.temperature, 4) }}
              </template>
            </el-table-column>
            <el-table-column
              prop="ece_before"
              :label="panelText('eceBefore')"
              width="140"
            >
              <template #default="{ row }">
                {{ formatScore(row.ece_before, 4) }}
              </template>
            </el-table-column>
            <el-table-column
              prop="ece_after"
              :label="panelText('eceAfter')"
              width="140"
            >
              <template #default="{ row }">
                <el-tag
                  v-if="Number.isFinite(row.ece_after)"
                  :type="row.ece_after < 0.05 ? 'success' : row.ece_after < 0.1 ? 'warning' : 'danger'"
                >
                  {{ formatScore(row.ece_after, 4) }}
                </el-tag>
                <span v-else>-</span>
              </template>
            </el-table-column>
            <el-table-column
              prop="sample_size"
              :label="$t('样本数')"
              width="100"
            />
            <el-table-column
              prop="fit_finished_at"
              :label="panelText('fitFinished')"
              min-width="190"
            >
              <template #default="{ row }">
                {{ fmtTime(row.fit_finished_at, timeFormat) }}
              </template>
            </el-table-column>
          </el-table>
        </el-card>
      </el-tab-pane>

      <el-tab-pane
        :label="panelText('policies')"
        name="policies"
      >
        <el-card>
          <template #header>
            <div class="card-header">
              <span>{{ panelText('policies') }} · {{ $t('已启用') }}</span>
              <el-button
                type="primary"
                :disabled="policiesLoading || !policiesLoaded"
                @click="showPolicyDialog()"
              >
                <el-icon><Plus /></el-icon>
                {{ panelText('newPolicy') }}
              </el-button>
            </div>
          </template>
          <el-table
            v-loading="policiesLoading"
            :data="policies"
            :empty-text="policiesLoading || policiesLoaded ? $t('暂无数据') : $t('加载失败')"
            stripe
          >
            <el-table-column
              prop="policy_id"
              :label="panelText('policy_id')"
              min-width="180"
            />
            <el-table-column
              prop="intent_type"
              :label="panelText('intent_type')"
              width="160"
            />
            <el-table-column
              v-for="field in policyScoreFields"
              :key="field"
              :prop="field"
              :label="panelText(field)"
              min-width="130"
            >
              <template #default="{ row }">
                {{ formatScore(row[field], 4) }}
              </template>
            </el-table-column>
            <el-table-column
              prop="review_sla_seconds"
              :label="panelText('review_sla_seconds')"
              min-width="140"
            />
            <el-table-column
              prop="version"
              :label="$t('版本')"
              width="80"
            />
            <el-table-column
              :label="$t('操作')"
              width="100"
              fixed="right"
            >
              <template #default="{ row }">
                <el-button
                  size="small"
                  @click="showPolicyDialog(row)"
                >
                  {{ $t('编辑') }}
                </el-button>
              </template>
            </el-table-column>
          </el-table>
        </el-card>
      </el-tab-pane>
    </el-tabs>

    <el-dialog
      v-model="policyDialogVisible"
      :title="isEditing ? `${$t('编辑')} · ${editingPolicy.policy_id}` : panelText('newPolicy')"
      width="min(640px, 94vw)"
      :close-on-click-modal="!savingPolicy"
      :close-on-press-escape="!savingPolicy"
      :show-close="!savingPolicy"
    >
      <el-alert
        :title="panelText('activate')"
        type="warning"
        :closable="false"
      />
      <el-form
        :model="editingPolicy"
        :disabled="savingPolicy"
        label-position="top"
        class="policy-form"
        @submit.prevent="savePolicy"
      >
        <el-form-item
          v-for="field in ['policy_id', 'intent_type']"
          :key="field"
          :label="panelText(field)"
          required
        >
          <el-input
            v-model="editingPolicy[field]"
            :name="field"
            :placeholder="field"
            :maxlength="64"
            :disabled="isEditing"
          />
        </el-form-item>
        <el-form-item
          v-for="field in policyScoreFields"
          :key="field"
          :label="panelText(field)"
          required
        >
          <el-input-number
            v-model="editingPolicy[field]"
            :name="field"
            :min="0"
            :max="1"
            :step="0.01"
            :precision="4"
          />
        </el-form-item>
        <el-form-item
          :label="panelText('review_sla_seconds')"
          required
        >
          <el-input-number
            v-model="editingPolicy.review_sla_seconds"
            name="review_sla_seconds"
            :min="1"
            :precision="0"
          />
        </el-form-item>
      </el-form>
      <el-alert
        v-if="newPolicyHasZeroDefault || policySaveFailed"
        :title="newPolicyHasZeroDefault ? panelText('zeroDefault') : $t('保存失败')"
        type="error"
        :closable="false"
      />
      <template #footer>
        <el-button
          :disabled="savingPolicy"
          @click="policyDialogVisible = false"
        >
          {{ $t('取消') }}
        </el-button>
        <el-button
          type="primary"
          :disabled="!policyValid"
          :loading="savingPolicy"
          @click="savePolicy"
        >
          {{ $t('保存') }}
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script>
const confidenceLabels = {
  zh: {
    total: '信号总数（24h）', session: '会话 ID', intent_conf: '意图置信', entity_comp: '实体完整度', ctx_relev: '上下文相关',
    rag_qual: 'RAG 质量', llm_entropy: 'LLM 熵', aggregated_conf: '综合置信度', dynamic_threshold: '动态阈值', decision: '决策', calculated: '计算时间',
    auto: '自动回复', llm_fallback: 'LLM 兜底', review: '审核队列', handoff: '转人工',
    calibration: '置信度校准', recentFits: '校准记录（最近 50 条）', signalType: '信号类型', method: '校准方法', temperature: '温度参数',
    eceBefore: '校准前 ECE', eceAfter: '校准后 ECE', fitFinished: '拟合完成时间',
    policies: '转人工阈值策略', newPolicy: '新建策略', policy_id: '策略 ID', intent_type: '意图类型', base_threshold: '基础阈值',
    customer_level_weight: '客户等级权重', timeslot_weight: '时段权重', agent_availability_weight: '坐席可用性权重',
    band_handoff_upper: '转人工区间上限', band_fallback_upper: 'LLM 兜底区间上限', band_review_upper: '审核区间上限', review_sla_seconds: '审核时限（秒）',
    zeroDefault: '新建时，零权重或零区间上限会被替换为默认值。请设置大于 0 的值。',
    activate: '保存后立即启用。相同 ID 会更新已有策略，同意图的其他策略会停用。'
  },
  en: {
    total: 'Signals (24h)', session: 'Session ID', intent_conf: 'Intent confidence', entity_comp: 'Entity completeness', ctx_relev: 'Context relevance',
    rag_qual: 'RAG quality', llm_entropy: 'LLM entropy', aggregated_conf: 'Overall confidence', dynamic_threshold: 'Dynamic threshold', decision: 'Decision', calculated: 'Calculated at',
    auto: 'Auto reply', llm_fallback: 'LLM fallback', review: 'Review queue', handoff: 'Agent handoff',
    calibration: 'Confidence calibration', recentFits: 'Latest 50 calibrations', signalType: 'Signal type', method: 'Method', temperature: 'Temperature',
    eceBefore: 'ECE before', eceAfter: 'ECE after', fitFinished: 'Fit completed',
    policies: 'Handoff thresholds', newPolicy: 'New policy', policy_id: 'Policy ID', intent_type: 'Intent type', base_threshold: 'Base threshold',
    customer_level_weight: 'Customer tier weight', timeslot_weight: 'Time slot weight', agent_availability_weight: 'Agent availability weight',
    band_handoff_upper: 'Handoff upper bound', band_fallback_upper: 'LLM fallback upper bound', band_review_upper: 'Review upper bound', review_sla_seconds: 'Review SLA (seconds)',
    zeroDefault: 'New policies replace zero weights and upper bounds with defaults. Enter values above 0.',
    activate: 'Saving immediately activates this policy, updates any policy with the same ID and disables other policies for this intent.'
  },
  ja: {
    total: '信号総数（24時間）', session: 'セッション ID', intent_conf: '意図の信頼度', entity_comp: 'エンティティの完全性', ctx_relev: '文脈の関連性',
    rag_qual: 'RAG 品質', llm_entropy: 'LLM エントロピー', aggregated_conf: '総合信頼度', dynamic_threshold: '動的しきい値', decision: '判定', calculated: '計算日時',
    auto: '自動返信', llm_fallback: 'LLM フォールバック', review: '確認待ち', handoff: '有人対応',
    calibration: '信頼度の較正', recentFits: '直近 50 件の較正記録', signalType: '信号タイプ', method: '較正方法', temperature: '温度',
    eceBefore: '較正前の ECE', eceAfter: '較正後の ECE', fitFinished: '推定完了日時',
    policies: '有人対応のしきい値', newPolicy: 'ポリシーを作成', policy_id: 'ポリシー ID', intent_type: '意図タイプ', base_threshold: '基本しきい値',
    customer_level_weight: '顧客ランクの重み', timeslot_weight: '時間帯の重み', agent_availability_weight: '担当者の空き状況の重み',
    band_handoff_upper: '有人対応の上限', band_fallback_upper: 'LLM 代替の上限', band_review_upper: '確認の上限', review_sla_seconds: '確認期限（秒）',
    zeroDefault: '新規作成時に重みや上限が 0 だと既定値に置き換わります。0 より大きい値を入力してください。',
    activate: '保存するとすぐに有効になります。同じ ID のポリシーは更新され、同じ意図の他のポリシーは無効になります。'
  },
  de: {
    total: 'Signale (24 Std.)', session: 'Sitzungs-ID', intent_conf: 'Absichtskonfidenz', entity_comp: 'Vollständigkeit der Entitäten', ctx_relev: 'Kontextrelevanz',
    rag_qual: 'RAG-Qualität', llm_entropy: 'LLM-Entropie', aggregated_conf: 'Gesamtkonfidenz', dynamic_threshold: 'Dynamische Schwelle', decision: 'Entscheidung', calculated: 'Berechnet am',
    auto: 'Automatische Antwort', llm_fallback: 'LLM-Fallback', review: 'Zur Prüfung', handoff: 'Übergabe',
    calibration: 'Konfidenzkalibrierung', recentFits: 'Letzte 50 Kalibrierungen', signalType: 'Signaltyp', method: 'Methode', temperature: 'Temperatur',
    eceBefore: 'ECE vorher', eceAfter: 'ECE nachher', fitFinished: 'Anpassung beendet',
    policies: 'Übergabeschwellen', newPolicy: 'Neue Regel', policy_id: 'Regel-ID', intent_type: 'Absichtstyp', base_threshold: 'Basisschwelle',
    customer_level_weight: 'Gewicht der Kundenstufe', timeslot_weight: 'Gewicht des Zeitfensters', agent_availability_weight: 'Gewicht der Verfügbarkeit',
    band_handoff_upper: 'Obergrenze Übergabe', band_fallback_upper: 'Obergrenze LLM-Fallback', band_review_upper: 'Obergrenze Prüfung', review_sla_seconds: 'Prüffrist (Sek.)',
    zeroDefault: 'Bei neuen Regeln werden Gewichte und Obergrenzen von 0 durch Standardwerte ersetzt. Geben Sie Werte über 0 ein.',
    activate: 'Speichern aktiviert die Regel sofort, aktualisiert eine Regel mit derselben ID und deaktiviert andere Regeln für diese Absicht.'
  },
  es: {
    total: 'Señales (24 h)', session: 'ID de sesión', intent_conf: 'Confianza de intención', entity_comp: 'Integridad de entidades', ctx_relev: 'Relevancia del contexto',
    rag_qual: 'Calidad de RAG', llm_entropy: 'Entropía del LLM', aggregated_conf: 'Confianza global', dynamic_threshold: 'Umbral dinámico', decision: 'Decisión', calculated: 'Fecha del cálculo',
    auto: 'Respuesta automática', llm_fallback: 'Respaldo del LLM', review: 'Cola de revisión', handoff: 'Transferencia a agente',
    calibration: 'Calibración de confianza', recentFits: 'Últimas 50 calibraciones', signalType: 'Tipo de señal', method: 'Método', temperature: 'Temperatura',
    eceBefore: 'ECE previo', eceAfter: 'ECE posterior', fitFinished: 'Fin del ajuste',
    policies: 'Umbrales de transferencia', newPolicy: 'Nueva política', policy_id: 'ID de política', intent_type: 'Tipo de intención', base_threshold: 'Umbral base',
    customer_level_weight: 'Peso del nivel del cliente', timeslot_weight: 'Peso de la franja horaria', agent_availability_weight: 'Peso de disponibilidad del agente',
    band_handoff_upper: 'Límite de transferencia', band_fallback_upper: 'Límite del respaldo del LLM', band_review_upper: 'Límite de revisión', review_sla_seconds: 'Plazo de revisión (s)',
    zeroDefault: 'Al crear una política, los pesos y límites de valor 0 se sustituyen por los predeterminados. Introduce valores mayores que 0.',
    activate: 'Al guardar se activa esta política de inmediato, se actualiza la del mismo ID y se desactivan las demás para esta intención.'
  },
  fr: {
    total: 'Signaux (24 h)', session: 'ID de session', intent_conf: 'Confiance dans l’intention', entity_comp: 'Complétude des entités', ctx_relev: 'Pertinence du contexte',
    rag_qual: 'Qualité RAG', llm_entropy: 'Entropie du LLM', aggregated_conf: 'Confiance globale', dynamic_threshold: 'Seuil dynamique', decision: 'Décision', calculated: 'Date du calcul',
    auto: 'Réponse automatique', llm_fallback: 'Repli sur le LLM', review: 'File de vérification', handoff: 'Transfert à un agent',
    calibration: 'Calibrage de la confiance', recentFits: '50 derniers calibrages', signalType: 'Type de signal', method: 'Méthode', temperature: 'Température',
    eceBefore: 'ECE avant', eceAfter: 'ECE après', fitFinished: 'Fin de l’ajustement',
    policies: 'Seuils de transfert', newPolicy: 'Nouvelle règle', policy_id: 'ID de règle', intent_type: 'Type d’intention', base_threshold: 'Seuil de base',
    customer_level_weight: 'Poids du niveau client', timeslot_weight: 'Poids du créneau', agent_availability_weight: 'Poids de la disponibilité des agents',
    band_handoff_upper: 'Limite de transfert', band_fallback_upper: 'Limite de repli sur le LLM', band_review_upper: 'Limite de vérification', review_sla_seconds: 'Délai de vérification (s)',
    zeroDefault: 'À la création, les poids et limites à 0 sont remplacés par les valeurs par défaut. Saisissez des valeurs positives.',
    activate: 'L’enregistrement active la règle immédiatement, met à jour celle de même ID et désactive les autres règles pour cette intention.'
  },
  pt: {
    total: 'Sinais (24 h)', session: 'ID da sessão', intent_conf: 'Confiança na intenção', entity_comp: 'Completude das entidades', ctx_relev: 'Relevância do contexto',
    rag_qual: 'Qualidade do RAG', llm_entropy: 'Entropia do LLM', aggregated_conf: 'Confiança global', dynamic_threshold: 'Limiar dinâmico', decision: 'Decisão', calculated: 'Data do cálculo',
    auto: 'Resposta automática', llm_fallback: 'Recurso ao LLM', review: 'Fila de revisão', handoff: 'Transferência para agente',
    calibration: 'Calibração de confiança', recentFits: 'Últimas 50 calibrações', signalType: 'Tipo de sinal', method: 'Método', temperature: 'Temperatura',
    eceBefore: 'ECE anterior', eceAfter: 'ECE posterior', fitFinished: 'Fim do ajuste',
    policies: 'Limiares de transferência', newPolicy: 'Nova política', policy_id: 'ID da política', intent_type: 'Tipo de intenção', base_threshold: 'Limiar base',
    customer_level_weight: 'Peso do nível do cliente', timeslot_weight: 'Peso do horário', agent_availability_weight: 'Peso da disponibilidade do agente',
    band_handoff_upper: 'Limite de transferência', band_fallback_upper: 'Limite de recurso ao LLM', band_review_upper: 'Limite de revisão', review_sla_seconds: 'Prazo de revisão (s)',
    zeroDefault: 'Ao criar uma política, pesos e limites iguais a 0 são substituídos pelos valores predefinidos. Insira valores superiores a 0.',
    activate: 'Guardar ativa imediatamente esta política, atualiza a do mesmo ID e desativa as outras para esta intenção.'
  },
  ru: {
    total: 'Сигналы за 24 ч', session: 'ID сеанса', intent_conf: 'Уверенность в намерении', entity_comp: 'Полнота сущностей', ctx_relev: 'Релевантность контекста',
    rag_qual: 'Качество RAG', llm_entropy: 'Энтропия LLM', aggregated_conf: 'Общая уверенность', dynamic_threshold: 'Динамический порог', decision: 'Решение', calculated: 'Время расчёта',
    auto: 'Автоответ', llm_fallback: 'Переход к LLM', review: 'Очередь проверки', handoff: 'Передача оператору',
    calibration: 'Калибровка уверенности', recentFits: 'Последние 50 калибровок', signalType: 'Тип сигнала', method: 'Метод', temperature: 'Температура',
    eceBefore: 'ECE до', eceAfter: 'ECE после', fitFinished: 'Окончание подбора',
    policies: 'Пороги передачи оператору', newPolicy: 'Новое правило', policy_id: 'ID правила', intent_type: 'Тип намерения', base_threshold: 'Базовый порог',
    customer_level_weight: 'Вес уровня клиента', timeslot_weight: 'Вес времени суток', agent_availability_weight: 'Вес доступности оператора',
    band_handoff_upper: 'Верхний предел передачи', band_fallback_upper: 'Верхний предел LLM', band_review_upper: 'Верхний предел проверки', review_sla_seconds: 'Срок проверки (с)',
    zeroDefault: 'При создании нулевые веса и пределы заменяются значениями по умолчанию. Укажите значения больше 0.',
    activate: 'Сохранение сразу активирует правило, обновляет правило с тем же ID и отключает другие правила для этого намерения.'
  },
  ar: {
    total: 'الإشارات خلال 24 ساعة', session: 'معرّف الجلسة', intent_conf: 'الثقة في النية', entity_comp: 'اكتمال الكيانات', ctx_relev: 'ملاءمة السياق',
    rag_qual: 'جودة RAG', llm_entropy: 'إنتروبيا LLM', aggregated_conf: 'الثقة الإجمالية', dynamic_threshold: 'العتبة الديناميكية', decision: 'القرار', calculated: 'وقت الحساب',
    auto: 'الرد التلقائي', llm_fallback: 'الرجوع إلى LLM', review: 'قائمة المراجعة', handoff: 'التحويل إلى موظف',
    calibration: 'معايرة الثقة', recentFits: 'آخر 50 معايرة', signalType: 'نوع الإشارة', method: 'طريقة المعايرة', temperature: 'درجة الحرارة',
    eceBefore: 'ECE قبل المعايرة', eceAfter: 'ECE بعد المعايرة', fitFinished: 'وقت انتهاء الملاءمة',
    policies: 'سياسات عتبة التحويل', newPolicy: 'سياسة جديدة', policy_id: 'معرّف السياسة', intent_type: 'نوع النية', base_threshold: 'العتبة الأساسية',
    customer_level_weight: 'وزن مستوى العميل', timeslot_weight: 'وزن الفترة الزمنية', agent_availability_weight: 'وزن توفّر الموظف',
    band_handoff_upper: 'الحد الأعلى للتحويل', band_fallback_upper: 'الحد الأعلى للرجوع إلى LLM', band_review_upper: 'الحد الأعلى للمراجعة', review_sla_seconds: 'مهلة المراجعة بالثواني',
    zeroDefault: 'عند الإنشاء تُستبدل الأوزان والحدود الصفرية بالقيم الافتراضية. أدخل قيماً أكبر من صفر.',
    activate: 'يؤدي الحفظ إلى تفعيل السياسة فورًا وتحديث أي سياسة تحمل المعرّف نفسه وتعطيل السياسات الأخرى للنية نفسها.'
  }
}
const confidenceMessages = Object.fromEntries(Object.entries(confidenceLabels).map(([locale, labels]) => [
  locale, Object.fromEntries(Object.entries(labels).map(([key, label]) => [key, () => label]))
]))
</script>

<script setup>
import { ref, onMounted, computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage } from 'element-plus'
import { fmtTime } from '@/utils/time'
import {
  getConfidenceSignals,
  getConfidenceSignalStats,
  getConfidenceCalibrations,
  getThresholdPolicies,
  upsertThresholdPolicy
} from '@/api/tuning'

const { t } = useI18n({ useScope: 'global' })
const { t: panelText } = useI18n({ useScope: 'local', messages: confidenceMessages })
const activeTab = ref('signals')
const timeFormat = { dateStyle: 'medium', timeStyle: 'medium' }
const bandCounts = ref(null)
const signalMetrics = computed(() => {
  const bands = bandCounts.value
  const count = band => bands ? (bands[band] ?? 0) : null
  return [
    { key: 'total', label: panelText('total'), count: bands && Object.values(bands).reduce((sum, value) => sum + value, 0) },
    { key: 'handoff', label: t('转人工触发'), count: count('handoff') },
    { key: 'llm_fallback', label: panelText('llm_fallback'), count: count('llm_fallback') },
    { key: 'review', label: panelText('review'), count: count('review') },
    { key: 'auto', label: t('高置信自动回复'), count: count('auto') }
  ]
})

async function loadStats() {
  try {
    const { days, bands } = await getConfidenceSignalStats({ days: 1 })
    if (days === 1 && bands && typeof bands === 'object' && !Array.isArray(bands) &&
      Object.values(bands).every(value => Number.isSafeInteger(value) && value >= 0)) {
      bandCounts.value = bands
    }
  } catch {
    bandCounts.value = null
  }
}

const signals = ref([])
const signalSearch = ref('')
const appliedSessionId = ref('')
const signalPage = ref(1)
const signalPageSize = ref(20)
const signalTotal = ref(0)
const signalsLoading = ref(false)
const signalsFailed = ref(false)
let latestSignalRequest = 0

function applySignalSearch() {
  const sessionId = signalSearch.value.trim()
  if (sessionId === appliedSessionId.value) return
  appliedSessionId.value = sessionId
  loadSignals(1)
}

function refreshSignals() {
  if (signalSearch.value.trim() !== appliedSessionId.value) return applySignalSearch()
  if (!signalsLoading.value) loadSignals()
}

async function loadSignals(page = signalPage.value, pageSize = signalPageSize.value) {
  const requestId = ++latestSignalRequest
  signalPage.value = page
  signalPageSize.value = pageSize
  signalsLoading.value = true
  signalsFailed.value = false
  try {
    const params = { page, page_size: pageSize }
    if (appliedSessionId.value) params.session_id = appliedSessionId.value
    const { list, total } = await getConfidenceSignals(params)
    if (requestId !== latestSignalRequest) return
    signals.value = list ?? []
    signalTotal.value = total
  } catch {
    if (requestId !== latestSignalRequest) return
    signals.value = []
    signalTotal.value = 0
    signalPage.value = 1
    signalsFailed.value = true
  } finally {
    if (requestId === latestSignalRequest) signalsLoading.value = false
  }
}

const calibrations = ref([])
const calibrationsLoading = ref(false)
const calibrationsFailed = ref(false)
async function loadCalibrations() {
  calibrationsLoading.value = true
  calibrationsFailed.value = false
  try {
    const { list } = await getConfidenceCalibrations({ page: 1, page_size: 50 })
    calibrations.value = list ?? []
  } catch {
    calibrations.value = []
    calibrationsFailed.value = true
  } finally {
    calibrationsLoading.value = false
  }
}

const policies = ref([])
const policiesLoading = ref(false)
const policiesLoaded = ref(false)
async function loadPolicies() {
  policiesLoading.value = true
  try {
    const { list } = await getThresholdPolicies()
    policies.value = list ?? []
    policiesLoaded.value = true
  } catch {
    policies.value = []
    policiesLoaded.value = false
  } finally {
    policiesLoading.value = false
  }
}

const policyDialogVisible = ref(false)
const isEditing = ref(false)
const savingPolicy = ref(false)
const policySaveFailed = ref(false)
const policyScoreDefaults = {
  base_threshold: null,
  customer_level_weight: 0.05,
  timeslot_weight: 0.05,
  agent_availability_weight: 0.10,
  band_handoff_upper: 0.40,
  band_fallback_upper: 0.60,
  band_review_upper: 0.75
}
const policyScoreFields = Object.keys(policyScoreDefaults)
const newPolicy = { policy_id: '', intent_type: '', ...policyScoreDefaults, review_sla_seconds: 30, version: 1 }
const editingPolicy = ref({ ...newPolicy })
const newPolicyHasZeroDefault = computed(() => !isEditing.value && policyScoreFields.some(field =>
  policyScoreDefaults[field] !== null && editingPolicy.value[field] === 0
))
const policyValid = computed(() => {
  const policy = editingPolicy.value
  return !newPolicyHasZeroDefault.value &&
    [policy.policy_id, policy.intent_type].every(value => value?.trim() && value.length <= 64) &&
    policy.base_threshold > 0 &&
    policyScoreFields.every(field => Number.isFinite(policy[field]) && policy[field] >= 0 && policy[field] <= 1) &&
    Number.isSafeInteger(policy.review_sla_seconds) && policy.review_sla_seconds >= 1 &&
    Number.isSafeInteger(policy.version) && policy.version >= 1
})

function showPolicyDialog(row) {
  policySaveFailed.value = false
  isEditing.value = Boolean(row)
  editingPolicy.value = row
    ? Object.fromEntries(Object.keys(newPolicy).map(field => [field, row[field]]))
    : { ...newPolicy }
  policyDialogVisible.value = true
}

async function savePolicy() {
  if (!policyValid.value || savingPolicy.value) return
  const policy = { ...editingPolicy.value }
  if (!isEditing.value) {
    policy.policy_id = policy.policy_id.trim()
    policy.intent_type = policy.intent_type.trim()
  }
  savingPolicy.value = true
  policySaveFailed.value = false
  try {
    await upsertThresholdPolicy(policy)
    ElMessage.success(t('保存成功'))
    policyDialogVisible.value = false
    await loadPolicies()
  } catch {
    policySaveFailed.value = true
  } finally {
    savingPolicy.value = false
  }
}

function formatScore(score, precision = 3) {
  return Number.isFinite(score) ? score.toFixed(precision) : '-'
}
function confTagType(score) {
  if (!Number.isFinite(score)) return 'info'
  if (score >= 0.7) return 'success'
  if (score >= 0.5) return 'warning'
  return 'danger'
}
function decisionLabel(band) {
  return ['auto', 'llm_fallback', 'review', 'handoff'].includes(band) ? panelText(band) : band || '-'
}
function decisionTagType(band) {
  if (band === 'auto') return 'success'
  if (band === 'review') return 'warning'
  if (band === 'handoff') return 'danger'
  return 'info'
}

onMounted(async () => {
  await Promise.all([loadSignals(), loadStats(), loadCalibrations(), loadPolicies()])
})
</script>

<style scoped>
.confidence-panel { padding: 16px; }
.header-card { margin-bottom: 16px; }
.header-content h2 { margin: 0 0 4px 0; font-size: 20px; }
.subtitle { color: #909399; margin: 0; font-size: 13px; }
.stats-row { display: grid; grid-template-columns: repeat(auto-fit, minmax(150px, 1fr)); gap: 16px; margin-bottom: 16px; }
.stat-item { text-align: center; }
.stat-label { color: #909399; font-size: 12px; margin-bottom: 8px; }
.stat-value { font-size: 28px; font-weight: 600; color: #303133; }
.content-tabs { background: #fff; }
.card-header { display: flex; flex-wrap: wrap; gap: 8px; justify-content: space-between; align-items: center; }
.policy-form { display: grid; grid-template-columns: repeat(auto-fit, minmax(210px, 1fr)); column-gap: 20px; margin-top: 16px; }
.policy-form .el-input-number { width: 100%; }
</style>
