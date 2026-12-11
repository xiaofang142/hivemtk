<template>
  <div class="leads-page">
    <div class="page-head">
      <div>
        <h2 class="page-title">
          判定证据回放
        </h2>
        <span class="page-sub">{{ t('subtitle') }}</span>
      </div>
    </div>

    <el-card shadow="never">
      <el-form
        inline
        @submit.prevent
      >
        <el-form-item label="判定ID">
          <el-input
            v-model="judgementId"
            :placeholder="t('idPlaceholder')"
            clearable
            style="width: 240px"
            @keyup.enter="load"
          />
        </el-form-item>
        <el-form-item>
          <el-button
            type="primary"
            :loading="loading"
            @click="load"
          >
            加载证据
          </el-button>
        </el-form-item>
      </el-form>

      <el-alert
        v-if="errorMessage"
        :title="errorMessage"
        type="error"
        :closable="false"
        show-icon
        class="replay-status"
      />

      <template v-if="detail">
        <el-descriptions
          :column="2"
          border
          class="judgement-summary"
        >
          <el-descriptions-item :label="t('outcome')">
            {{ outcomeLabel }}
          </el-descriptions-item>
          <el-descriptions-item :label="t('score')">
            <span data-testid="judgement-score">{{ result.intent_score ?? detail.intent_score ?? t('notRecorded') }}</span>
          </el-descriptions-item>
          <el-descriptions-item :label="t('rubric')">
            {{ result.score_rubric_version || detail.score_rubric_version || t('notRecorded') }}
          </el-descriptions-item>
          <el-descriptions-item label="证据完整">
            <el-tag :type="evidenceComplete ? 'success' : 'warning'">
              {{ evidenceComplete ? '完整' : '不完整' }}
            </el-tag>
          </el-descriptions-item>
          <el-descriptions-item
            :label="t('summary')"
            :span="2"
          >
            {{ result.summary || detail.summary || t('notRecorded') }}
          </el-descriptions-item>
          <el-descriptions-item
            :label="t('missingInfo')"
            :span="2"
          >
            <span data-testid="missing-info">{{ missingInfoLabel }}</span>
          </el-descriptions-item>
          <el-descriptions-item
            :label="t('reason')"
            :span="2"
          >
            {{ result.reason || detail.reason || t('notRecorded') }}
          </el-descriptions-item>
        </el-descriptions>

        <h3 class="section-title">
          {{ t('references') }}
        </h3>
        <el-table
          :data="citedRows"
          :empty-text="t('noReferences')"
          data-testid="cited-evidence"
          border
          stripe
        >
          <el-table-column
            prop="reference"
            label="证据消息ID"
            min-width="160"
          />
          <el-table-column
            :label="t('sourceMessageId')"
            prop="sourceMessageId"
            min-width="180"
          />
          <el-table-column
            :label="t('author')"
            min-width="150"
          >
            <template #default="{ row }">
              <div>{{ row.senderName || row.senderId || t('notRecorded') }}</div>
              <div v-if="row.senderName && row.senderId && row.senderId !== row.senderName">
                {{ row.senderId }}
              </div>
            </template>
          </el-table-column>
          <el-table-column
            :label="t('original')"
            min-width="340"
          >
            <template #default="{ row }">
              <div class="evidence-original">
                {{ row.content || t(row.ambiguous ? 'ambiguousReference' : 'missingMessage') }}
              </div>
              <el-tag
                v-if="!row.complete"
                type="warning"
                size="small"
              >
                不完整
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column
            :label="t('sentAt')"
            prop="sentAt"
            min-width="200"
          />
        </el-table>
        <h3 class="section-title">
          {{ t('detections') }}
        </h3>
      </template>

      <el-table
        v-loading="loading"
        :data="rows"
        border
        stripe
        :empty-text="emptyText"
      >
        <el-table-column
          prop="type"
          label="检测类型"
          width="110"
        >
          <template #default="{ row }">
            <el-tag size="small">
              {{ typeLabel(row.type) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="证据完整"
          width="100"
        >
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="row.complete ? 'success' : 'danger'"
            >
              {{ row.complete ? '完整' : '不完整' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          label="降级"
          width="80"
        >
          <template #default="{ row }">
            <el-tag
              v-if="row.degraded"
              size="small"
              type="warning"
            >
              降级
            </el-tag>
            <span v-else>-</span>
          </template>
        </el-table-column>
        <el-table-column
          label="证据消息ID"
          min-width="200"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            {{ join(row.evidence_message_ids) }}
          </template>
        </el-table-column>
        <el-table-column
          label="载荷"
          min-width="260"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            {{ stringify(row.payload) }}
          </template>
        </el-table-column>
        <el-table-column
          prop="reason"
          label="说明"
          min-width="200"
          show-overflow-tooltip
        />
      </el-table>
    </el-card>
  </div>
</template>

<script setup>
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage } from 'element-plus'
import { leadsApi } from '@/api/leads'
import { getLeadMiningJudgementDetail } from '@/api/leadMining'

const replayMessages = {
  zh: {
    subtitle: '回放判定引用的原文、作者与评分；兼容历史检测证据',
    idPlaceholder: '输入完整判定ID',
    outcome: '判定结果', score: '意向评分', rubric: '评分规则版本', summary: '判定摘要',
    missingInfo: '缺失项', noneMissing: '无缺失项', reason: '判定依据', references: '判定引用证据',
    sourceMessageId: '原消息ID', author: '原文作者', original: '原文', sentAt: '消息时间', detections: '检测证据',
    notRecorded: '未记录', noReferences: '该判定未引用消息证据', missingMessage: '快照中缺少该引用消息，无法回放原文',
    ambiguousReference: '引用消息ID对应多条快照消息，无法确定原文与作者',
    invalidSnapshot: '判定快照格式无效，无法回放证据', idle: '输入判定ID后加载', loading: '正在加载判定证据',
    noEvidence: '该判定暂无检测证据', notFound: '判定记录不存在', failed: '加载判定证据失败',
    matched: '命中线索', unmatched: '未命中线索', recall: '候选召回', verdict: '线索判定'
  },
  en: {
    subtitle: 'Replay cited messages, authors and scores, including historical detection evidence',
    idPlaceholder: 'Enter the full judgement ID',
    outcome: 'Judgement', score: 'Intent score', rubric: 'Scoring rubric', summary: 'Summary',
    missingInfo: 'Missing information', noneMissing: 'No missing information', reason: 'Reason', references: 'Cited evidence',
    sourceMessageId: 'Source message ID', author: 'Original author', original: 'Original message', sentAt: 'Message time', detections: 'Detection evidence',
    notRecorded: 'Not recorded', noReferences: 'This judgement cites no messages', missingMessage: 'The cited message is missing from the snapshot',
    ambiguousReference: 'The reference matches multiple snapshot messages; the original message and author cannot be determined',
    invalidSnapshot: 'Invalid judgement snapshot; evidence cannot be replayed', idle: 'Enter a judgement ID to load evidence', loading: 'Loading judgement evidence',
    noEvidence: 'No detection evidence recorded for this judgement', notFound: 'Judgement not found', failed: 'Failed to load judgement evidence',
    matched: 'Lead detected', unmatched: 'No lead detected', recall: 'Candidate recall', verdict: 'Lead verdict'
  },
  ja: {
    subtitle: '引用メッセージ、作者、スコアを再生し、過去の検出証拠にも対応します',
    idPlaceholder: '判定IDをすべて入力',
    outcome: '判定結果', score: '意向スコア', rubric: '採点基準', summary: '判定概要',
    missingInfo: '不足情報', noneMissing: '不足情報なし', reason: '判定理由', references: '引用証拠',
    sourceMessageId: '元メッセージID', author: '元の投稿者', original: '原文', sentAt: '送信日時', detections: '検出証拠',
    notRecorded: '未記録', noReferences: '引用メッセージはありません', missingMessage: '引用メッセージがスナップショットにありません',
    ambiguousReference: '引用IDに一致するメッセージが複数あるため、原文と作者を特定できません',
    invalidSnapshot: '判定スナップショットが無効なため再生できません', idle: '判定IDを入力して読み込んでください', loading: '判定証拠を読み込み中',
    noEvidence: 'この判定の検出証拠はありません', notFound: '判定が見つかりません', failed: '判定証拠の読み込みに失敗しました',
    matched: 'リード検出', unmatched: 'リードなし', recall: '候補抽出', verdict: 'リード判定'
  },
  de: {
    subtitle: 'Zitierte Nachrichten, Autoren und Bewertungen sowie frühere Erkennungsbelege anzeigen',
    idPlaceholder: 'Vollständige Bewertungs-ID eingeben',
    outcome: 'Ergebnis', score: 'Absichtswert', rubric: 'Bewertungsregel', summary: 'Zusammenfassung',
    missingInfo: 'Fehlende Angaben', noneMissing: 'Keine fehlenden Angaben', reason: 'Begründung', references: 'Zitierte Belege',
    sourceMessageId: 'Ursprüngliche Nachrichten-ID', author: 'Ursprünglicher Autor', original: 'Originalnachricht', sentAt: 'Nachrichtenzeit', detections: 'Erkennungsbelege',
    notRecorded: 'Nicht erfasst', noReferences: 'Diese Bewertung zitiert keine Nachrichten', missingMessage: 'Die zitierte Nachricht fehlt im Snapshot',
    ambiguousReference: 'Die Referenz passt zu mehreren Snapshot-Nachrichten; Originalnachricht und Autor sind nicht eindeutig',
    invalidSnapshot: 'Ungültiger Snapshot; Belege können nicht angezeigt werden', idle: 'Bewertungs-ID zum Laden eingeben', loading: 'Belege werden geladen',
    noEvidence: 'Keine Erkennungsbelege für diese Bewertung', notFound: 'Bewertung nicht gefunden', failed: 'Belege konnten nicht geladen werden',
    matched: 'Lead erkannt', unmatched: 'Kein Lead erkannt', recall: 'Kandidatensuche', verdict: 'Lead-Bewertung'
  },
  ru: {
    subtitle: 'Просмотр цитируемых сообщений, авторов, оценок и прежних свидетельств обнаружения',
    idPlaceholder: 'Введите полный ID решения',
    outcome: 'Результат', score: 'Оценка намерения', rubric: 'Правила оценки', summary: 'Сводка',
    missingInfo: 'Недостающие сведения', noneMissing: 'Нет недостающих сведений', reason: 'Основание', references: 'Цитируемые свидетельства',
    sourceMessageId: 'ID исходного сообщения', author: 'Автор оригинала', original: 'Исходное сообщение', sentAt: 'Время сообщения', detections: 'Свидетельства обнаружения',
    notRecorded: 'Не записано', noReferences: 'В решении нет ссылок на сообщения', missingMessage: 'Цитируемое сообщение отсутствует в снимке',
    ambiguousReference: 'Ссылка соответствует нескольким сообщениям снимка; исходное сообщение и автор неоднозначны',
    invalidSnapshot: 'Неверный снимок решения; просмотр невозможен', idle: 'Введите ID решения для загрузки', loading: 'Загрузка свидетельств решения',
    noEvidence: 'Нет свидетельств обнаружения для этого решения', notFound: 'Решение не найдено', failed: 'Не удалось загрузить свидетельства',
    matched: 'Лид обнаружен', unmatched: 'Лид не обнаружен', recall: 'Поиск кандидатов', verdict: 'Решение по лиду'
  },
  pt: {
    subtitle: 'Reveja mensagens citadas, autores e pontuações, incluindo evidências de detecções anteriores',
    idPlaceholder: 'Insira o ID completo da avaliação',
    outcome: 'Resultado', score: 'Pontuação de intenção', rubric: 'Regra de pontuação', summary: 'Resumo',
    missingInfo: 'Informações em falta', noneMissing: 'Nenhuma informação em falta', reason: 'Motivo', references: 'Evidências citadas',
    sourceMessageId: 'ID da mensagem original', author: 'Autor original', original: 'Mensagem original', sentAt: 'Data da mensagem', detections: 'Evidências de detecção',
    notRecorded: 'Não registrado', noReferences: 'Esta avaliação não cita mensagens', missingMessage: 'A mensagem citada está ausente no registro',
    ambiguousReference: 'A referência corresponde a várias mensagens do registro; não é possível determinar o original e o autor',
    invalidSnapshot: 'Registro da avaliação inválido; não é possível rever as evidências', idle: 'Insira um ID de avaliação para carregar', loading: 'Carregando evidências da avaliação',
    noEvidence: 'Nenhuma evidência de detecção nesta avaliação', notFound: 'Avaliação não encontrada', failed: 'Falha ao carregar as evidências',
    matched: 'Lead detectado', unmatched: 'Nenhum lead detectado', recall: 'Busca de candidatos', verdict: 'Avaliação do lead'
  },
  fr: {
    subtitle: 'Consultez les messages cités, leurs auteurs et les scores, y compris les anciennes preuves de détection',
    idPlaceholder: 'Saisissez l’identifiant complet de l’évaluation',
    outcome: 'Résultat', score: 'Score d’intention', rubric: 'Règle de notation', summary: 'Résumé',
    missingInfo: 'Informations manquantes', noneMissing: 'Aucune information manquante', reason: 'Motif', references: 'Preuves citées',
    sourceMessageId: 'Identifiant du message source', author: 'Auteur original', original: 'Message original', sentAt: 'Date du message', detections: 'Preuves de détection',
    notRecorded: 'Non enregistré', noReferences: 'Cette évaluation ne cite aucun message', missingMessage: 'Le message cité est absent de l’instantané',
    ambiguousReference: 'La référence correspond à plusieurs messages ; le message original et son auteur sont indéterminés',
    invalidSnapshot: 'Instantané invalide ; les preuves ne peuvent pas être affichées', idle: 'Saisissez un identifiant d’évaluation pour charger', loading: 'Chargement des preuves',
    noEvidence: 'Aucune preuve de détection pour cette évaluation', notFound: 'Évaluation introuvable', failed: 'Échec du chargement des preuves',
    matched: 'Prospect détecté', unmatched: 'Aucun prospect détecté', recall: 'Recherche de candidats', verdict: 'Évaluation du prospect'
  },
  es: {
    subtitle: 'Revise los mensajes citados, autores y puntuaciones, incluidas las pruebas de detecciones anteriores',
    idPlaceholder: 'Introduzca el ID completo de la evaluación',
    outcome: 'Resultado', score: 'Puntuación de intención', rubric: 'Regla de puntuación', summary: 'Resumen',
    missingInfo: 'Información faltante', noneMissing: 'No falta información', reason: 'Motivo', references: 'Pruebas citadas',
    sourceMessageId: 'ID del mensaje original', author: 'Autor original', original: 'Mensaje original', sentAt: 'Fecha del mensaje', detections: 'Pruebas de detección',
    notRecorded: 'Sin registrar', noReferences: 'Esta evaluación no cita mensajes', missingMessage: 'El mensaje citado no está en la instantánea',
    ambiguousReference: 'La referencia coincide con varios mensajes; no se pueden determinar el original ni el autor',
    invalidSnapshot: 'Instantánea no válida; no se pueden mostrar las pruebas', idle: 'Introduzca un ID de evaluación para cargar', loading: 'Cargando pruebas de la evaluación',
    noEvidence: 'No hay pruebas de detección para esta evaluación', notFound: 'Evaluación no encontrada', failed: 'No se pudieron cargar las pruebas',
    matched: 'Lead detectado', unmatched: 'Ningún lead detectado', recall: 'Búsqueda de candidatos', verdict: 'Evaluación del lead'
  },
  ar: {
    subtitle: 'عرض الرسائل المستشهد بها ومؤلفيها ودرجاتها، مع أدلة الكشف السابقة',
    idPlaceholder: 'أدخل معرف التقييم بالكامل',
    outcome: 'نتيجة التقييم', score: 'درجة النية', rubric: 'قواعد التقييم', summary: 'الملخص',
    missingInfo: 'المعلومات الناقصة', noneMissing: 'لا توجد معلومات ناقصة', reason: 'السبب', references: 'الأدلة المستشهد بها',
    sourceMessageId: 'معرف الرسالة الأصلية', author: 'كاتب الرسالة الأصلية', original: 'الرسالة الأصلية', sentAt: 'وقت الرسالة', detections: 'أدلة الكشف',
    notRecorded: 'غير مسجل', noReferences: 'لا يستشهد هذا التقييم بأي رسائل', missingMessage: 'الرسالة المستشهد بها غير موجودة في اللقطة',
    ambiguousReference: 'يطابق المرجع عدة رسائل في اللقطة؛ لا يمكن تحديد الرسالة الأصلية وكاتبها',
    invalidSnapshot: 'لقطة التقييم غير صالحة؛ لا يمكن عرض الأدلة', idle: 'أدخل معرف التقييم لتحميل الأدلة', loading: 'جار تحميل أدلة التقييم',
    noEvidence: 'لا توجد أدلة كشف لهذا التقييم', notFound: 'التقييم غير موجود', failed: 'تعذر تحميل أدلة التقييم',
    matched: 'تم اكتشاف عميل محتمل', unmatched: 'لم يتم اكتشاف عميل محتمل', recall: 'استرجاع المرشحين', verdict: 'تقييم العميل المحتمل'
  }
}

const { t } = useI18n({
  useScope: 'local',
  messages: Object.fromEntries(Object.entries(replayMessages).map(([locale, labels]) => [
    locale,
    Object.fromEntries(Object.entries(labels).map(([key, label]) => [key, () => label]))
  ]))
})

const judgementId = ref('')
const loading = ref(false)
const rows = ref([])
const detail = ref(null)
const context = ref({})
const result = ref({})
const loadState = ref('idle')
const errorMessage = ref('')
let requestVersion = 0

const emptyText = computed(() => errorMessage.value || t({ idle: 'idle', loading: 'loading', loaded: 'noEvidence' }[loadState.value]))
const judgementMatched = computed(() => result.value.is_lead ?? detail.value?.matched)
const outcomeLabel = computed(() => {
  const matched = judgementMatched.value
  return typeof matched === 'boolean' ? t(matched ? 'matched' : 'unmatched') : t('notRecorded')
})
const missingInfoLabel = computed(() => Array.isArray(result.value.missing_info)
  ? result.value.missing_info.join('、') || t('noneMissing') : t('notRecorded'))
const citedRows = computed(() => {
  const references = Array.isArray(result.value.evidence_msg_ids) ? result.value.evidence_msg_ids : []
  const messages = Array.isArray(context.value.Evidence?.Messages) ? context.value.Evidence.Messages : []
  return [...new Set(references)].map(reference => {
    const candidates = snapshotText(reference) ? messages.filter(message => message && [
      message.id == null ? '' : `hub:${message.id}`, message.msg_id, message.message_id
    ].includes(reference)) : []
    const message = candidates.length === 1 ? candidates[0] : undefined
    const senderName = snapshotText(message?.sender_name)
    const senderId = snapshotText(message?.sender_id)
    const content = snapshotText(message?.content)
    return {
      reference: snapshotText(reference) || t('notRecorded'),
      sourceMessageId: message?.msg_id || message?.message_id || t('notRecorded'),
      senderName,
      senderId,
      content,
      sentAt: message?.sent_at || message?.occurred_at || t('notRecorded'),
      ambiguous: candidates.length > 1,
      complete: !!content && !!(senderName || senderId)
    }
  })
})
const evidenceComplete = computed(() => detail.value?.evidence_complete === true && !detail.value.degraded &&
  (citedRows.value.length > 0 || judgementMatched.value === false) && citedRows.value.every(row => row.complete))

watch(judgementId, () => {
  requestVersion += 1
  clearReplay()
  loading.value = false
  loadState.value = 'idle'
}, { flush: 'sync' })

function clearReplay() {
  rows.value = []
  detail.value = null
  context.value = {}
  result.value = {}
  errorMessage.value = ''
}

function snapshotText(value) {
  return typeof value === 'string' && value.trim() ? value : ''
}

function parseSnapshot(snapshot) {
  try {
    const parsed = typeof snapshot === 'string' ? JSON.parse(snapshot || '{}') : snapshot ?? {}
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) return parsed
  } catch {
    throw new Error(t('invalidSnapshot'))
  }
  throw new Error(t('invalidSnapshot'))
}

function hitRows(response) {
  if (Array.isArray(response)) return response
  if (Array.isArray(response?.list)) return response.list
  throw new Error(t('failed'))
}

function typeLabel(type) {
  return { keyword: '关键词', semantic: '语义关键词', llm: 'LLM', recall: t('recall'), verdict: t('verdict') }[type] || type
}

function join(list) {
  return Array.isArray(list) ? list.join('、') : ''
}

function stringify(value) {
  try {
    return JSON.stringify(value)
  } catch {
    return String(value)
  }
}

async function load() {
  const requestedId = judgementId.value.trim()
  const version = ++requestVersion
  clearReplay()
  if (!requestedId) {
    loadState.value = 'idle'
    ElMessage.warning('请输入判定ID')
    return
  }
  loading.value = true
  loadState.value = 'loading'
  try {
    let record
    let missingRecordError
    try {
      record = await getLeadMiningJudgementDetail(requestedId, { _silent: true })
    } catch (error) {
      if ((error?.status ?? error?.response?.status) !== 404) throw error
      missingRecordError = error
    }
    if (version !== requestVersion) return
    if (!missingRecordError && (!record || record.judgement_id !== requestedId)) throw new Error(t('failed'))
    const savedContext = parseSnapshot(record?.context_json)
    const savedResult = parseSnapshot(record?.result_json)
    const savedHits = Array.isArray(savedContext.Hits) ? savedContext.Hits : []
    const hits = savedHits.length || Array.isArray(savedResult.evidence_msg_ids)
      ? savedHits : hitRows(await leadsApi.judgementHits(requestedId))
    if (version !== requestVersion) return
    if (missingRecordError && !hits.length) throw missingRecordError
    detail.value = record || null
    context.value = savedContext
    result.value = savedResult
    rows.value = hits
    loadState.value = 'loaded'
  } catch (error) {
    if (version !== requestVersion) return
    clearReplay()
    errorMessage.value = error?.message || t((error?.status ?? error?.response?.status) === 404 ? 'notFound' : 'failed')
    loadState.value = 'loaded'
  } finally {
    if (version === requestVersion) loading.value = false
  }
}
</script>

<style scoped>
.leads-page { padding: 16px; }
.page-head { margin-bottom: 12px; }
.page-title { margin: 0; font-size: 18px; }
.page-sub { color: #909399; font-size: 12px; }
.replay-status, .judgement-summary { margin-bottom: 16px; }
.section-title { margin: 20px 0 12px; font-size: 15px; }
.evidence-original { white-space: pre-wrap; overflow-wrap: anywhere; }
</style>
