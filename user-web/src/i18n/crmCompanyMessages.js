const zh = {
  title: '公司主数据', subtitle: '维护公司档案，按客户或公司查看关联关系。', add: '新增公司', editCompany: '编辑公司',
  search: '查询', reset: '重置', keyword: '关键词', keywordHint: '公司名称、官网或行业', name: '公司名称',
  region: '地区', industry: '行业', tags: '公司标签', tagHint: '输入完整标签', editTags: '输入标签后按回车',
  website: '官网', note: '备注', actions: '操作', edit: '编辑', remove: '删除', cancel: '取消', save: '保存',
  customer: '客户', company: '公司', contacts: '关联客户', companies: '关联公司', primary: '主公司', regular: '普通关系',
  setPrimary: '设为主公司', demote: '降为普通关系', unlink: '解除关联', confirmUnlink: '确定解除这条关系吗？其他关联将保留。',
  confirmRemove: '删除公司将解除其全部客户关系，确定删除吗？', confirm: '操作确认', linked: '已更新关联',
  link: '关联', account: '来源账号', type: '关系类型', status: '关系状态', selectCustomer: '选择客户查看其关联公司',
  linkGuide: '选择可见档案进行关联。每位客户最多有一家主公司，切换后原主公司保留为普通关系。',
  createGuide: '账号受限时，请同时关联一位可写客户。', companyGuide: '公司名称不能为空', noCompanies: '暂无匹配的公司',
  noLinks: '暂无关联', retired: '已停用', history: '历史值', loadFailed: '公司加载失败，请重试', retry: '重试',
  dictFailed: '行业加载失败，请重试', saved: '保存成功', saveFailed: '保存失败', removed: '删除成功', removeFailed: '删除失败',
  linkFailed: '关联更新失败', readFailed: '关联加载失败，请重试', denied: '无权访问该档案', guide: '操作指引',
  guideFilters: '用行业和完整标签组合筛选公司。', guideRows: '点关联客户查看联系人、切换主公司或解绑。',
  guideReverse: '选择客户后，可查看并维护该客户关联的所有可见公司。', guideCreate: '填写公司名称，选择行业并添加公司专属标签。',
}

const en = {
  title: 'Companies', subtitle: 'Manage company records and view links from either side.', add: 'Add company', editCompany: 'Edit company',
  search: 'Search', reset: 'Reset', keyword: 'Keyword', keywordHint: 'Company, website or industry', name: 'Company name',
  region: 'Region', industry: 'Industry', tags: 'Company tags', tagHint: 'Exact tag', editTags: 'Press Enter to add a tag',
  website: 'Website', note: 'Notes', actions: 'Actions', edit: 'Edit', remove: 'Delete', cancel: 'Cancel', save: 'Save',
  customer: 'Customer', company: 'Company', contacts: 'Linked customers', companies: 'Linked companies', primary: 'Primary company', regular: 'Other company',
  setPrimary: 'Make primary', demote: 'Remove primary status', unlink: 'Unlink', confirmUnlink: 'Remove this link? Other links will be kept.',
  confirmRemove: 'Delete this company and remove all its customer links?', confirm: 'Confirm', linked: 'Link updated',
  link: 'Link', account: 'Source account', type: 'Relationship', status: 'Status', selectCustomer: 'Select a customer to view linked companies',
  linkGuide: 'Select a record you can access. Each customer can have one primary company. Switching keeps the previous company linked.',
  createGuide: 'If your access is limited, link a customer you can edit.', companyGuide: 'Enter a company name', noCompanies: 'No matching companies',
  noLinks: 'No linked records', retired: 'Disabled', history: 'Historical', loadFailed: 'Could not load companies. Try again.', retry: 'Retry',
  dictFailed: 'Could not load industries. Try again.', saved: 'Saved', saveFailed: 'Save failed', removed: 'Deleted', removeFailed: 'Delete failed',
  linkFailed: 'Could not update link', readFailed: 'Could not load links. Try again.', denied: 'You do not have access to this record.', guide: 'Guide',
  guideFilters: 'Filter companies by industry and exact tag.', guideRows: 'Open Linked customers to review contacts, change the primary company or unlink records.',
  guideReverse: 'Select a customer to manage the companies you can access for that customer.', guideCreate: 'Enter the company name, select its industry and add company-specific tags.',
}

function messageFunctions(labels) {
  return Object.fromEntries(Object.entries(labels).map(([key, label]) => [key, () => label]))
}

export const crmCompanyMessages = { zh: messageFunctions(zh), en: messageFunctions(en) }
