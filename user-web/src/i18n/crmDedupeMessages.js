export const crmDedupeMessages = {
  zh: {
    dedupe: {
      title: () => '客户去重与合并', scan: () => '扫描重复', resume: () => '继续查重',
      guide: () => '先核对姓名、编号、账号和冲突项，再选择要保留的客户。相似名称只供复核，不会自动合并。',
      limit: () => '每批客户数', threshold: () => '名称阈值', same: () => '仅同账号内比对', scope: () => '查重范围',
      customer: () => '客户', Contact: () => '联系人', Supplier: () => '供应商', ServiceProvider: () => '服务商',
      scopeHint: () => '默认扫描客户，可选关联档案类型',
      partial: () => '尚未覆盖全部可见客户，请继续查重', covered: () => '已覆盖全部可见客户',
      preview: () => '关联档案仅供预览，多种业务角色可以同时保留。', scanRange: () => '已扫描客户',
      left: () => '记录 A', right: () => '记录 B', account: () => '账号', unassigned: () => '未绑定',
      basis: () => '命中依据', conflicts: () => '冲突项', actions: () => '操作', review: () => '复核合并', exclude: () => '本轮排除',
      reason: () => '合并原因', choose: () => '请选择要保留的主档', note: () => '另一档的关联将迁移到主档，原账号归属保留。',
      confirm: () => '确认合并', cancel: () => '取消', success: () => '合并成功', failed: () => '合并失败',
      audit: () => '合并审计', query: () => '查询', placeholder: () => '输入主档或旧客户编号', noAudit: () => '暂无合并记录',
      auditFailed: () => '查询审计失败', mergeId: () => '合并编号', primary: () => '主档', secondary: () => '被合并', rule: () => '规则',
      operator: () => '操作人', time: () => '时间', readOnly: () => '仅可查看',
      name: () => '名称相似度', phone: () => '手机号', email: () => '邮箱', external_id: () => '外部 ID', role: () => '业务角色',
      douyin_open_id: () => '抖音 OpenID', xiaohongshu_id: () => '小红书 ID', unionid: () => 'UnionID',
      matches: () => '命中', restore: () => '恢复本轮排除', excluded: () => '候选已在本轮排除',
    },
    dedupeFeedback: {
      initial: () => '点击「扫描重复」开始',
      scanning: () => '正在扫描重复候选…',
      completed: () => '未发现重复候选',
      failed: () => '扫描失败，请重试'
    }
  },
  en: {
    dedupe: {
      title: () => 'Review duplicate customers', scan: () => 'Scan duplicates', resume: () => 'Continue scan',
      guide: () => 'Check the names, IDs, accounts and conflicts before choosing a customer to keep. Similar names never trigger automatic merges.',
      limit: () => 'Customers per batch', threshold: () => 'Name threshold', same: () => 'Compare within each account', scope: () => 'Scan scope',
      customer: () => 'Customers', Contact: () => 'Contact', Supplier: () => 'Supplier', ServiceProvider: () => 'Service provider',
      scopeHint: () => 'Default: customers; optionally add related record types',
      partial: () => 'Some visible customers remain unchecked. Continue the scan.', covered: () => 'All visible customers checked',
      preview: () => 'Related profiles are for review only. A person can hold several roles.', scanRange: () => 'Customers checked',
      left: () => 'Record A', right: () => 'Record B', account: () => 'Account', unassigned: () => 'Unassigned',
      basis: () => 'Match evidence', conflicts: () => 'Conflicts', actions: () => 'Actions', review: () => 'Review merge', exclude: () => 'Exclude this run',
      reason: () => 'Reason', choose: () => 'Choose the customer to keep', note: () => 'Related records will move to this customer and retain their original accounts.',
      confirm: () => 'Confirm merge', cancel: () => 'Cancel', success: () => 'Customers merged', failed: () => 'Merge failed',
      audit: () => 'Merge history', query: () => 'Search', placeholder: () => 'Current or previous customer ID', noAudit: () => 'No merge history',
      auditFailed: () => 'Unable to load merge history', mergeId: () => 'Merge ID', primary: () => 'Kept', secondary: () => 'Merged', rule: () => 'Rule',
      operator: () => 'Operator', time: () => 'Time', readOnly: () => 'View only',
      name: () => 'Name similarity', phone: () => 'Phone', email: () => 'Email', external_id: () => 'External ID', role: () => 'Business role',
      douyin_open_id: () => 'Douyin OpenID', xiaohongshu_id: () => 'Xiaohongshu ID', unionid: () => 'UnionID',
      matches: () => 'Matched', restore: () => 'Restore excluded pairs', excluded: () => 'Pairs excluded for this scan',
    },
    dedupeFeedback: {
      initial: () => 'Click “Scan duplicates” to start',
      scanning: () => 'Scanning for duplicate candidates…',
      completed: () => 'No duplicate candidates found',
      failed: () => 'Scan failed. Please try again'
    }
  },
  ja: {
    dedupeFeedback: {
      initial: () => '「重複をスキャン」をクリックして開始',
      scanning: () => '重複候補をスキャン中…',
      completed: () => '重複候補は見つかりませんでした',
      failed: () => 'スキャンに失敗しました。再試行してください'
    }
  },
  ar: {
    dedupeFeedback: {
      initial: () => 'انقر على «فحص التكرارات» للبدء',
      scanning: () => 'جارٍ البحث عن مرشحين مكررين…',
      completed: () => 'لم يتم العثور على مرشحين مكررين',
      failed: () => 'فشل الفحص. يرجى المحاولة مرة أخرى'
    }
  },
  es: {
    dedupeFeedback: {
      initial: () => 'Haz clic en «Buscar duplicados» para empezar',
      scanning: () => 'Buscando candidatos duplicados…',
      completed: () => 'No se encontraron candidatos duplicados',
      failed: () => 'La búsqueda falló. Vuelve a intentarlo'
    }
  },
  fr: {
    dedupeFeedback: {
      initial: () => 'Cliquez sur « Rechercher les doublons » pour commencer',
      scanning: () => 'Recherche de doublons potentiels…',
      completed: () => 'Aucun doublon potentiel trouvé',
      failed: () => 'La recherche a échoué. Veuillez réessayer'
    }
  },
  de: {
    dedupeFeedback: {
      initial: () => 'Zum Starten auf „Duplikate suchen“ klicken',
      scanning: () => 'Mögliche Duplikate werden gesucht…',
      completed: () => 'Keine möglichen Duplikate gefunden',
      failed: () => 'Suche fehlgeschlagen. Bitte erneut versuchen'
    }
  },
  ru: {
    dedupeFeedback: {
      initial: () => 'Нажмите «Найти дубликаты», чтобы начать',
      scanning: () => 'Поиск кандидатов на дублирование…',
      completed: () => 'Кандидаты на дублирование не найдены',
      failed: () => 'Поиск не удался. Попробуйте ещё раз'
    }
  },
  pt: {
    dedupeFeedback: {
      initial: () => 'Clique em «Procurar duplicados» para começar',
      scanning: () => 'A procurar candidatos duplicados…',
      completed: () => 'Nenhum candidato duplicado encontrado',
      failed: () => 'A procura falhou. Tente novamente'
    }
  }
}
