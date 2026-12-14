import { fullscreenMessages } from './fullscreenMessages'

const metricMessages = {
  zh: {
    builder: '大屏构建',
    totalLeads: '总线索', leadsToday: '今日线索', totalCustomers: '总客户', totalOrders: '订单总数',
    verifiedLeads: '已验证线索', verificationRate: '验证率',
    leads: '线索', customers: '客户', orders: '订单',
    trend: '近 30 天趋势（截至昨日）', sources: '线索来源分布', topSources: '线索来源 TOP5',
    totals: '线索、客户与订单（独立总数）', activities: '实时活动', regions: '线索地区分布',
    weeklyRatio: '订单数 / 线索数', thisWeek: '本周', lastWeek: '上周',
    missingRatio: '— 表示数据缺失或返回值为 0。无分母、零订单和比值不足 1% 时均可能返回 0。'
  },
  en: {
    builder: 'Dashboard builder',
    totalLeads: 'Total leads', leadsToday: 'Leads today', totalCustomers: 'Total customers', totalOrders: 'Total orders',
    verifiedLeads: 'Verified leads', verificationRate: 'Verification rate',
    leads: 'Leads', customers: 'Customers', orders: 'Orders',
    trend: '30 days through yesterday', sources: 'Lead sources', topSources: 'Top 5 lead sources',
    totals: 'Independent totals for leads, customers and orders', activities: 'Live activity', regions: 'Leads by region',
    weeklyRatio: 'Orders / leads', thisWeek: 'This week', lastWeek: 'Last week',
    missingRatio: '— indicates a missing value or a reported zero. Zero can mean no leads, no orders or a ratio below 1%.'
  },
  ja: {
    builder: 'ダッシュボード作成',
    totalLeads: '総リード数', leadsToday: '本日のリード数', totalCustomers: '総顧客数', totalOrders: '総注文数',
    verifiedLeads: '確認済みリード', verificationRate: '確認率',
    leads: 'リード', customers: '顧客', orders: '注文',
    trend: '昨日までの 30 日間の推移', sources: 'リードの流入元', topSources: '流入元上位 5 件',
    totals: 'リード・顧客・注文の個別合計', activities: 'リアルタイムの活動', regions: '地域別リード数',
    weeklyRatio: '注文数 / リード数', thisWeek: '今週', lastWeek: '先週',
    missingRatio: '— はデータがないか、返された値が 0 です。リードや注文がない場合、または比率が 1% 未満の場合は 0 になります。'
  },
  ar: {
    builder: 'إنشاء لوحة',
    totalLeads: 'إجمالي العملاء المحتملين', leadsToday: 'العملاء المحتملون اليوم', totalCustomers: 'إجمالي العملاء', totalOrders: 'إجمالي الطلبات',
    verifiedLeads: 'العملاء المحتملون المؤكدون', verificationRate: 'نسبة التحقق',
    leads: 'العملاء المحتملون', customers: 'العملاء', orders: 'الطلبات',
    trend: 'آخر 30 يومًا حتى أمس', sources: 'مصادر العملاء المحتملين', topSources: 'أهم 5 مصادر للعملاء المحتملين',
    totals: 'إجماليات مستقلة للعملاء المحتملين والعملاء والطلبات', activities: 'النشاط المباشر', regions: 'العملاء المحتملون حسب المنطقة',
    weeklyRatio: 'الطلبات / العملاء المحتملون', thisWeek: 'هذا الأسبوع', lastWeek: 'الأسبوع الماضي',
    missingRatio: 'تشير — إلى قيمة مفقودة أو صفر. قد يعني الصفر عدم وجود عملاء محتملين أو طلبات أو أن النسبة أقل من 1٪.'
  },
  de: {
    builder: 'Dashboard erstellen',
    totalLeads: 'Leads gesamt', leadsToday: 'Leads heute', totalCustomers: 'Kunden gesamt', totalOrders: 'Bestellungen gesamt',
    verifiedLeads: 'Verifizierte Leads', verificationRate: 'Verifizierungsquote',
    leads: 'Leads', customers: 'Kunden', orders: 'Bestellungen',
    trend: '30 Tage bis einschließlich gestern', sources: 'Lead-Quellen', topSources: 'Top 5 der Lead-Quellen',
    totals: 'Separate Summen für Leads, Kunden und Bestellungen', activities: 'Live-Aktivitäten', regions: 'Leads nach Region',
    weeklyRatio: 'Bestellungen / Leads', thisWeek: 'Diese Woche', lastWeek: 'Letzte Woche',
    missingRatio: '— bedeutet, dass der Wert fehlt oder als 0 gemeldet wurde. Gründe für 0 sind fehlende Leads, keine Bestellungen oder ein Anteil unter 1 %.'
  },
  es: {
    builder: 'Crear panel',
    totalLeads: 'Total de prospectos', leadsToday: 'Prospectos de hoy', totalCustomers: 'Total de clientes', totalOrders: 'Total de pedidos',
    verifiedLeads: 'Prospectos verificados', verificationRate: 'Tasa de verificación',
    leads: 'Prospectos', customers: 'Clientes', orders: 'Pedidos',
    trend: 'Últimos 30 días hasta ayer', sources: 'Origen de los prospectos', topSources: '5 principales fuentes de prospectos',
    totals: 'Totales independientes de prospectos, clientes y pedidos', activities: 'Actividad en directo', regions: 'Prospectos por región',
    weeklyRatio: 'Pedidos / prospectos', thisWeek: 'Esta semana', lastWeek: 'Semana pasada',
    missingRatio: '— indica un dato ausente o un cero informado. Puede haber cero prospectos, cero pedidos o una proporción inferior al 1 %.'
  },
  fr: {
    builder: 'Créer un tableau de bord',
    totalLeads: 'Total des prospects', leadsToday: 'Prospects du jour', totalCustomers: 'Total des clients', totalOrders: 'Total des commandes',
    verifiedLeads: 'Prospects vérifiés', verificationRate: 'Taux de vérification',
    leads: 'Prospects', customers: 'Clients', orders: 'Commandes',
    trend: '30 jours jusqu’à hier inclus', sources: 'Sources des prospects', topSources: '5 principales sources de prospects',
    totals: 'Totaux distincts des prospects, clients et commandes', activities: 'Activité en direct', regions: 'Prospects par région',
    weeklyRatio: 'Commandes / prospects', thisWeek: 'Cette semaine', lastWeek: 'Semaine dernière',
    missingRatio: '— indique une valeur absente ou égale à zéro. Le zéro peut correspondre à une absence de prospects ou de commandes, ou à un ratio inférieur à 1 %.'
  },
  pt: {
    builder: 'Criar painel',
    totalLeads: 'Total de leads', leadsToday: 'Leads de hoje', totalCustomers: 'Total de clientes', totalOrders: 'Total de pedidos',
    verifiedLeads: 'Leads verificados', verificationRate: 'Taxa de verificação',
    leads: 'Leads', customers: 'Clientes', orders: 'Pedidos',
    trend: 'Últimos 30 dias até ontem', sources: 'Origens dos leads', topSources: '5 principais origens dos leads',
    totals: 'Totais independentes de leads, clientes e pedidos', activities: 'Atividade em tempo real', regions: 'Leads por região',
    weeklyRatio: 'Pedidos / leads', thisWeek: 'Esta semana', lastWeek: 'Semana passada',
    missingRatio: '— indica um valor ausente ou informado como zero. Zero pode significar ausência de leads ou pedidos, ou proporção abaixo de 1%.'
  },
  ru: {
    builder: 'Конструктор панели',
    totalLeads: 'Всего лидов', leadsToday: 'Лиды сегодня', totalCustomers: 'Всего клиентов', totalOrders: 'Всего заказов',
    verifiedLeads: 'Проверенные лиды', verificationRate: 'Доля проверенных лидов',
    leads: 'Лиды', customers: 'Клиенты', orders: 'Заказы',
    trend: '30 дней по вчерашний день', sources: 'Источники лидов', topSources: '5 основных источников лидов',
    totals: 'Отдельные итоги по лидам, клиентам и заказам', activities: 'Текущая активность', regions: 'Лиды по регионам',
    weeklyRatio: 'Заказы / лиды', thisWeek: 'Эта неделя', lastWeek: 'Прошлая неделя',
    missingRatio: '— означает отсутствие данных или полученный ноль. Ноль возможен при отсутствии лидов или заказов и при отношении менее 1 %.'
  }
}

export const dashboardMessages = Object.fromEntries(Object.entries(metricMessages).map(([locale, labels]) => [
  locale,
  { ...fullscreenMessages[locale], ...Object.fromEntries(Object.entries(labels).map(([key, label]) => [key, () => label])) }
]))
