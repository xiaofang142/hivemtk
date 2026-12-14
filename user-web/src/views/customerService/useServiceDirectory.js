import { computed, onMounted, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import i18n from '@/i18n'
import { isUserReportedError } from '@/utils/errorReporting'

const { t } = i18n.global

export function useServiceDirectory({ list, create, update, remove, groupField, fieldLimits }) {
  const rows = ref([])
  const loading = ref(false)
  const loadFailed = ref(false)
  const saving = ref(false)
  const dialogVisible = ref(false)
  const groupFilter = ref('')
  const groups = computed(() => [...new Set(rows.value.map(row => row[groupField]).filter(Boolean))])
  const busy = computed(() => loading.value || saving.value)

  async function load() {
    if (loading.value) return
    loading.value = true
    loadFailed.value = false
    try {
      const response = await list()
      const records = response === null ? [] : Array.isArray(response) ? response : response?.list
      if (!Array.isArray(records) || records.some(row => !Number.isInteger(row?.id) || row.id < 1 || row.id > 0xffffffff)) {
        loadFailed.value = true
        return
      }
      rows.value = records
      if (!groups.value.includes(groupFilter.value)) groupFilter.value = ''
    } catch {
      loadFailed.value = true
    } finally {
      loading.value = false
    }
  }

  async function save(id, payload) {
    if (busy.value || !dialogVisible.value) return
    if (!Number.isSafeInteger(payload.sort_order)) {
      ElMessage.warning(t('serviceTools.integerOrder'))
      return
    }
    for (const [field, [label, limit]] of Object.entries(fieldLimits())) {
      if (Array.from(payload[field] ?? '').length > limit) {
        ElMessage.warning(t('serviceTools.tooLong', { label, limit }))
        return
      }
    }
    saving.value = true
    try {
      if (id === null) await create(payload)
      else await update(id, payload)
      dialogVisible.value = false
      ElMessage.success(id === null ? t('已创建') : t('已更新'))
      await load()
    } catch (error) {
      if (!isUserReportedError(error)) ElMessage.error(t('操作失败'))
    } finally {
      saving.value = false
    }
  }

  async function confirmRemoval(id, name) {
    if (busy.value) return
    saving.value = true
    try {
      await ElMessageBox.confirm(t('serviceTools.confirmRemoval', { name }), t('确认'), { type: 'warning' })
      await remove(id)
      ElMessage.success(t('删除成功'))
      await load()
    } catch (error) {
      if (!isUserReportedError(error)) ElMessage.error(t('删除失败'))
    } finally {
      saving.value = false
    }
  }

  onMounted(load)
  return { rows, groups, groupFilter, loading, loadFailed, busy, saving, dialogVisible, load, save, confirmRemoval }
}
