export const CLUE_TYPE_OPTIONS = Object.freeze([
  { value: '1', label: 'QQ', tagType: 'info', sort: 1, group: 'clue' },
  { value: '2', label: '微信', tagType: 'success', sort: 2, group: 'clue' },
  { value: '3', label: '电话', tagType: 'warning', sort: 3, group: 'clue' },
  { value: '4', label: 'Telegram', tagType: 'primary', sort: 4, group: 'clue' },
  { value: '5', label: 'WhatsApp', tagType: 'success', sort: 5, group: 'clue' },
  { value: '6', label: 'Twitter/X', tagType: 'info', sort: 6, group: 'clue' },
  { value: '7', label: '企业微信', tagType: 'success', sort: 7, group: 'clue' },
  { value: '8', label: '智能线索发掘', tagType: 'primary', sort: 8, group: 'clue' },
  { value: '9', label: '抖音', tagType: 'danger', sort: 9, group: 'clue' },
  { value: '10', label: '快手', tagType: 'warning', sort: 10, group: 'clue' },
  { value: '11', label: '小红书', tagType: 'danger', sort: 11, group: 'clue' },
  { value: '12', label: '闲鱼', tagType: 'warning', sort: 12, group: 'clue' },
  { value: '13', label: '飞书', tagType: 'success', sort: 13, group: 'clue' },
  { value: '14', label: 'TikTok', tagType: 'danger', sort: 14, group: 'clue' },
  { value: '15', label: '网页组件', tagType: 'primary', sort: 15, group: 'clue' },
  { value: '16', label: '邮件', tagType: 'info', sort: 16, group: 'clue' },
  { value: '17', label: '短信', tagType: 'info', sort: 17, group: 'clue' },
  { value: '18', label: 'GEO 决策链捕获', tagType: 'primary', sort: 18, group: 'clue' },
  { value: '99', label: '自定义', tagType: 'info', sort: 19, group: 'clue' }
]);

export const CLUE_TYPE_OPTIONS_LEGACY = Object.freeze([
  { value: '1', label: 'QQ',         tagType: 'info', sort: 1, group: 'legacy' },
  { value: '2', label: '微信',       tagType: 'success', sort: 2, group: 'legacy' },
  { value: '3', label: '电话',       tagType: 'warning', sort: 3, group: 'legacy' },
  { value: '4', label: 'Telegram',   tagType: 'primary', sort: 4, group: 'legacy' },
  { value: '5', label: 'Whatsapp',   tagType: 'success', sort: 5, group: 'legacy' },
  { value: '6', label: 'twitter',    tagType: 'info', sort: 6, group: 'legacy' }
]);

const buildLabelMap = (options) => options.reduce((acc, option) => {
  acc[option.value] = option.label
  acc[String(option.value)] = option.label
  return acc
}, {});

export const CLUE_TYPE_LABEL_MAP = Object.freeze(buildLabelMap(CLUE_TYPE_OPTIONS))

export const getClueTypeLabel = (value) => {
  if (value === undefined || value === null || value === '') return '-'
  return CLUE_TYPE_LABEL_MAP[value] || `未知类型 ${value}`
};

export const getClueTypeOptions = () => CLUE_TYPE_OPTIONS;

export default {
  CLUE_TYPE_OPTIONS,
  CLUE_TYPE_OPTIONS_LEGACY,
  CLUE_TYPE_LABEL_MAP,
  getClueTypeLabel,
  getClueTypeOptions
}
