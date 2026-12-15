import { ref, computed, reactive } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { http } from '@/utils/request'
import i18n from '@/i18n'
import {
  createSession,
  closeSession as closeSess,
  switchSessionHandler,
  blacklistSession,
  unblacklistUser,
  listBlacklist
} from '@/api/customerSession.js'
import { goOnline, goOffline, updateAgentStatus } from '@/api/customerService.js'
import { isUserReportedError } from '@/utils/errorReporting'

export function useSessionActions({ currentSession, currentHandler, inputMsg, myAgentId, replySending, switchingSessions = reactive(new Set()) }) {
  // —— 坐席状态 ——
  const myStatus = ref('offline');

  // —— SOP 阶段 ——
  const sopStage = ref('')

  // —— 黑名单 ——
  const blacklistDialogVisible = ref(false);
  const blacklistItems = ref([])
  const blacklistLoading = ref(false)
  const blacklistedSessionIds = ref([])

  const handlerSwitching = computed(() => switchingSessions.has(currentSession.value?.id))

  // —— AI 摘要生成 loading(独立于 handlerSwitching,仅控制摘要按钮状态) ——
  const summaryLoading = ref(false)

  const currentHandlerComputed = currentHandler ||
    computed(() => (currentSession.value?.handlerType === 'human' ? 'human' : 'ai'))

  // 由容器注入:结束后/拉黑后刷新会话列表(语义与原 loadSessions 一致)
  let reloadSessions = () => {}
  const setReload = (fn) => { if (fn) reloadSessions = fn }

  const aiSummaryCurrent = async () => {
    if (!currentSession.value) return ElMessage.warning('请先选择会话')
    const sid = currentSession.value.sessionId || currentSession.value.session_id
    try {
      summaryLoading.value = true
      const res = await http.post(`/api/customer-sessions/${sid}/ai-summary`)
      const d = res?.data || res || {}
      ElMessageBox.alert(d.summary || '摘要生成完成', 'AI 会话摘要（' + (d.sentiment || 'neutral') + '）', { confirmButtonText: '知道了' })
    } catch (e) {
      if (!isUserReportedError(e)) ElMessage.error(e?.message || '摘要生成失败')
    } finally { summaryLoading.value = false }
  };

  const exportTranscriptCurrent = async () => {
    if (!currentSession.value) return ElMessage.warning('请先选择会话')
    const sid = currentSession.value.sessionId || currentSession.value.session_id
    // 直链 window.open 不带 Authorization，实测恒 401；改走带令牌的 blob 下载。
    try {
      const blob = await http.get(`/api/customer-sessions/${sid}/transcript`, { format: 'csv' }, { responseType: 'blob' })
      const url = URL.createObjectURL(blob)
      const a = document.createElement('a')
      a.href = url
      a.download = `session-${sid}-transcript.csv`
      document.body.appendChild(a)
      a.click()
      a.remove()
      URL.revokeObjectURL(url)
    } catch (e) {
      if (!isUserReportedError(e)) ElMessage.error(e?.message || '导出失败')
    }
  }

  const snoozeCurrent = async () => {
    if (!currentSession.value) return ElMessage.warning('请先选择会话')
    const sid = currentSession.value.sessionId || currentSession.value.session_id
    try {
      await http.post(`/api/customer-sessions/${sid}/snooze`, { hours: 2 })
      ElMessage.success('会话已暂缓 2 小时')
    } catch (e) { if (!isUserReportedError(e)) ElMessage.error(e?.message || '暂缓失败') }
  }

  const setPriorityCurrent = async () => {
    if (!currentSession.value) return ElMessage.warning('请先选择会话')
    const sid = currentSession.value.sessionId || currentSession.value.session_id
    try {
      const { value } = await ElMessageBox.prompt('输入优先级 0 普通 / 1 低 / 2 高 / 3 紧急', '设置优先级', { inputValue: String(currentSession.value.priority ?? 0) })
      await http.put(`/api/customer-sessions/${sid}/priority`, { level: Number(value) })
      currentSession.value.priority = Number(value)
      ElMessage.success('优先级已更新')
    } catch (e) {
      if (!isUserReportedError(e)) ElMessage.error(e?.message || '设置失败')
    }
  }

  const showCreateSession = async () => {
    try {
      const { value } = await ElMessageBox.prompt('请输入客户ID', '新建会话')
      if (value) {
        await createSession({
          platform: 'web',
          account_id: 'default',
          user_id: value,
          user_name: value
        })
        ElMessage.success(i18n.global.t('会话已创建'))
        reloadSessions()
      }
    } catch  { /* 忽略：清理/存储/恢复类 best-effort 操作 */ }
  }

  const closeSession = async () => {
    const session = currentSession.value
    if (!session) return
    try {
      await ElMessageBox.confirm('确定结束该会话？', '确认', { type: 'warning' })
      if (currentSession.value !== session) return
      await closeSess(session.id)
      session.status = 'closed'
      if (currentSession.value !== session) return
      ElMessage.success(i18n.global.t('会话已结束'))
      inputMsg.value = ''
      currentSession.value = null
      reloadSessions()
    } catch (e) {
      if (!isUserReportedError(e)) ElMessage.error(i18n.global.t('操作失败'))
    }
  }

  const changeHandler = async (target) => {
    const session = currentSession.value
    const sessionHandler = session?.handlerType === 'human' ? 'human' : 'ai'
    if (!session || handlerSwitching.value || replySending?.value || sessionHandler === target) return
    const closed = () => ['closed', 'resolved'].includes(session.status)
    if (closed()) return
    switchingSessions.add(session.id)
    try {
      if (target === 'ai') {
        await ElMessageBox.confirm(i18n.global.t('sessionReply.releasePrompt'), i18n.global.t('确认'), { type: 'warning' })
        if (currentSession.value !== session || closed() || session.handlerType !== 'human') return
      }
      const receipt = await switchSessionHandler(session.id, target, target === 'human' ? '坐席主动接管' : '')
      if (closed()) return
      if (String(receipt?.session_id) !== String(session.id) || receipt?.handler_type !== target) {
        if (currentSession.value === session) ElMessage.error(i18n.global.t('sessionReply.switchFailed'))
        return
      }
      session.handlerType = target
      session.status = target === 'human' ? 'human_handling' : 'waiting'
      if (currentSession.value === session) ElMessage.success(i18n.global.t(target === 'human' ? 'sessionReply.takenOver' : 'sessionReply.released'))
    } catch (e) {
      if (currentSession.value === session && e !== 'cancel' && e !== 'close' && !isUserReportedError(e)) {
        ElMessage.error(i18n.global.t('sessionReply.switchFailed'))
      }
    } finally {
      switchingSessions.delete(session.id)
    }
  }

  const handleTakeover = () => changeHandler('human')
  const handleRelease = () => changeHandler('ai')

  const saveSopStage = async () => {
    if (!currentSession.value || !sopStage.value) return
    ElMessage.success(`已标记 SOP 阶段：${sopStage.value}`);
  };

  const sendCoupon = () => {
    if (!currentSession.value) return
    inputMsg.value = '【优惠券】新人专享 8 折，输入 COUPON8 立减';
    ElMessage.success('已准备优惠券话术，可直接发送')
  };
  const sendProductCard = () => {
    if (!currentSession.value) return
    inputMsg.value = '【商品卡片】热卖推荐：XXX 蓝莓味爆款 ¥99'
    ElMessage.success('已准备商品卡话术，可直接发送')
  }
  const blacklist = async () => {
    const session = currentSession.value
    if (!session) return
    let reason;
    try {
      const promptRes = await ElMessageBox.prompt('请输入拉黑原因（选填）', '拉黑访客', {
        type: 'warning',
        confirmButtonText: '确认拉黑',
        cancelButtonText: '取消',
        inputPlaceholder: '例如：恶意刷屏 / 辱骂客服 / 欺诈风险'
      });
      reason = promptRes?.value || ''
    } catch  {
      return;
    }
    try {
      if (currentSession.value !== session) return
      await blacklistSession(session.id, reason, 0)
      if (!blacklistedSessionIds.value.includes(session.id)) {
        blacklistedSessionIds.value = [...blacklistedSessionIds.value, session.id]
      }
      session.status = 'closed'
      if (currentSession.value !== session) return
      ElMessage.success('已加入黑名单，该会话已关闭')
      reloadSessions()
    } catch (e) {
      if (!isUserReportedError(e)) ElMessage.error('拉黑失败：' + (e?.message || ''))
    }
  }

  const openBlacklistDialog = async () => {
    blacklistDialogVisible.value = true
    await loadBlacklist()
  };

  const loadBlacklist = async () => {
    blacklistLoading.value = true
    try {
      const res = await listBlacklist({ page: 1, page_size: 50 })
      const list = Array.isArray(res) ? res : (res?.list || res?.data || []);
      blacklistItems.value = list
    } catch (e) {
      blacklistItems.value = []
      if (!isUserReportedError(e)) ElMessage.error('加载黑名单失败：' + (e?.message || ''))
    } finally {
      blacklistLoading.value = false
    }
  }

  const handleUnblacklist = async (item) => {
    const userId = item.user_id ?? item.UserID ?? item.userId
    const platform = item.platform ?? item.Platform ?? 'web'
    if (!userId) {
      ElMessage.warning('缺少 user_id，无法解除')
      return
    }
    try {
      await ElMessageBox.confirm(`确定解除 ${userId} 的黑名单？`, '解除拉黑', { type: 'warning' })
      await unblacklistUser(userId, platform)
      ElMessage.success('已解除拉黑')
      await loadBlacklist()
    } catch (e) {
      if (!isUserReportedError(e)) ElMessage.error('解除失败：' + (e?.message || ''))
    }
  };

  const handleStatusChange = async (newStatus) => {
    try {
      if (myAgentId.value) {
        if (newStatus === 'online') {
          await goOnline(myAgentId.value)
        } else if (newStatus === 'offline') {
          await goOffline(myAgentId.value)
        } else {
          await updateAgentStatus(myAgentId.value, { status: newStatus })
        }
        ElMessage.success(`已切换至${newStatus === 'online' ? '在线' : newStatus === 'busy' ? '忙碌' : '离线'}`)
      } else {
        ElMessage.info(i18n.global.t('未检测到坐席身份，状态仅本地保存'))
      }
    } catch (e) {
      if (!isUserReportedError(e)) ElMessage.error('状态切换失败：' + (e?.message || ''))
      myStatus.value = 'offline';
    }
  };

  return {
    myStatus,
    sopStage,
    handlerSwitching,
    blacklistedSessionIds,
    blacklistDialogVisible,
    blacklistItems,
    blacklistLoading,
    setReload,
    aiSummaryCurrent,
    exportTranscriptCurrent,
    snoozeCurrent,
    setPriorityCurrent,
    showCreateSession,
    closeSession,
    handleTakeover,
    handleRelease,
    saveSopStage,
    sendCoupon,
    sendProductCard,
    blacklist,
    openBlacklistDialog,
    loadBlacklist,
    handleUnblacklist,
    handleStatusChange
  }
}
