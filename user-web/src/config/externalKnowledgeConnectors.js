export const CONNECTOR_CREDENTIAL_FIELDS = Object.freeze({
  notion: Object.freeze([
    Object.freeze({ key: 'token', label: 'Internal Integration Token', placeholder: 'secret_xxx / ntn_xxx' })
  ]),
  feishu: Object.freeze([
    Object.freeze({ key: 'app_id', label: 'App ID', placeholder: 'cli_xxx' }),
    Object.freeze({ key: 'app_secret', label: 'App Secret', placeholder: '飞书开放平台应用密钥' })
  ]),
  dingtalk: Object.freeze([
    Object.freeze({ key: 'app_key', label: 'AppKey', placeholder: '钉钉开放平台 AppKey' }),
    Object.freeze({ key: 'app_secret', label: 'AppSecret', placeholder: '钉钉开放平台 AppSecret' })
  ]),
  crm: Object.freeze([
    Object.freeze({ key: 'webhook_url', label: 'Webhook URL', placeholder: 'https://crm.example.com/api' }),
    Object.freeze({ key: 'api_key', label: 'API Key（可选）', placeholder: 'Bearer Token' })
  ])
})

export function connectorCredentialFields(source) {
  return CONNECTOR_CREDENTIAL_FIELDS[source] || []
}

export const EXTERNAL_IMPORT_SOURCES = Object.freeze([
  Object.freeze({ value: 'custom', label: '通用 JSON' }),
  Object.freeze({
    value: 'feishu',
    label: '飞书',
    docIdKey: 'feishu_doc_id',
    docIdLabel: '飞书 DocID',
    docIdPlaceholder: '如:doccnXYZ123'
  }),
  Object.freeze({
    value: 'notion',
    label: 'Notion',
    docIdKey: 'notion_page_id',
    docIdLabel: 'Notion PageID',
    docIdPlaceholder: 'Notion 页面 ID'
  }),
  Object.freeze({
    value: 'dingtalk',
    label: '钉钉（未接入）',
    docIdKey: 'dingtalk_doc_id',
    docIdLabel: '钉钉 DocID',
    docIdPlaceholder: '钉钉文档 ID',
    disabled: true,
    hint: '钉钉文档自动抓取尚未接入：请改用「通用 JSON」粘贴内容，或由钉钉侧调用 OpenAPI 推送 items。'
  })
])

export function findExternalImportSource(source) {
  return EXTERNAL_IMPORT_SOURCES.find(item => item.value === source) || EXTERNAL_IMPORT_SOURCES[0]
}
