import i18n from '@/i18n'

const messages = {
  zh: {
    tags: '标签', add: '添加标签', name: '请输入标签名', manual: '关闭标签可移除人工来源',
    profile: '撤销画像建议', import: '移除导入来源', removed: '已移除该来源'
  },
  en: {
    tags: 'Tags', add: 'Add tag', name: 'Enter a tag name', manual: 'Close to remove the manual source',
    profile: 'Remove profile suggestion', import: 'Remove import source', removed: 'Tag source removed'
  }
}

export const tagText = key => messages[i18n.global.locale.value.startsWith('zh') ? 'zh' : 'en'][key]
