export const accountGrantMessages = {
  zh: {
    title: '业务账号授权', filter: '按员工筛选', refresh: '刷新', create: '新增授权', edit: '编辑', editTitle: '编辑授权',
    guide: '同一员工和账号的授权同时生效。撤销一条后，其他授权仍然有效。',
    allAccounts: '该员工可通过管理员角色或全量数据范围访问所有账号，撤销单条授权不会缩小访问范围。',
    empty: '暂无授权记录', employee: '员工', channel: '渠道', account: '账号', source: '授权来源', industry: '行业',
    channelGrant: '渠道授权', businessGrant: '业务授权', allIndustries: '全行业', ownership: '客户范围',
    onlyOwned: '仅本人负责', anyOwner: '不限负责人', scope: '权限', read: '只读', write: '读写', manage: '管理',
    invalid: '无效规则', created: '创建时间', actions: '操作', revoke: '撤销', cancel: '取消', save: '保存',
    selectUser: '请选择员工', selectChannel: '请选择渠道', selectAccount: '请选择账号', selectIndustry: '请选择一个或多个行业',
    disabled: '已停用', chooseActive: '请选择启用的行业，或明确勾选全行业',
    channelHint: '按账号设置行业、负责人和读写权限。每个员工在同一账号只能配置一条渠道授权。',
    businessHint: '业务授权覆盖该账号所有行业和负责人。即使渠道授权更窄，员工仍可按这条规则访问。',
    duplicate: '已有相同来源的授权，请在列表中编辑原规则。', saved: '授权已保存', revoked: '授权已撤销',
    confirm: '确认撤销员工 #{user} 在 {account} 的{source}（{industries}，{owner}，{scope}）？',
    remaining: '撤销后，该账号仍有以下授权', noOther: '当前列表中该员工在此账号没有其他授权。',
    help: '查看授权说明', unavailable: '授权记录加载失败，请刷新重试。', dictionaryUnavailable: '行业字典加载失败，请刷新后再选择行业。'
  },
  en: {
    title: 'Business account access', filter: 'Filter by employee', refresh: 'Refresh', create: 'Add grant', edit: 'Edit', editTitle: 'Edit grant',
    guide: 'Grants for the same employee and account apply together. Revoking one keeps the others in effect.',
    allAccounts: 'All accounts are accessible through this employee’s admin role or full data scope. Revoking a grant will not reduce that access.',
    empty: 'No grants', employee: 'Employee', channel: 'Channel', account: 'Account', source: 'Grant source', industry: 'Industry',
    channelGrant: 'Channel grant', businessGrant: 'Business grant', allIndustries: 'All industries', ownership: 'Customers',
    onlyOwned: 'Owned only', anyOwner: 'Any owner', scope: 'Access', read: 'Read only', write: 'Read and write', manage: 'Manage',
    invalid: 'Invalid rule', created: 'Created', actions: 'Actions', revoke: 'Revoke', cancel: 'Cancel', save: 'Save',
    selectUser: 'Select an employee', selectChannel: 'Select a channel', selectAccount: 'Select an account', selectIndustry: 'Select one or more industries',
    disabled: 'Disabled', chooseActive: 'Select active industries or explicitly allow all industries.',
    channelHint: 'Choose industries, ownership and access for this account. Each employee can have one channel grant per account.',
    businessHint: 'Business grants cover every industry and owner for this account, even when the channel grant is narrower.',
    duplicate: 'A grant from this source already exists. Edit the existing rule in the list.', saved: 'Grant saved', revoked: 'Grant revoked',
    confirm: 'Revoke the {source} for employee #{user} on {account} ({industries}, {owner}, {scope})?',
    remaining: 'Grants that will remain for this account', noOther: 'No other grants are listed for this employee and account.',
    help: 'Explain grants', unavailable: 'Could not load grants. Refresh to try again.', dictionaryUnavailable: 'Could not load industries. Refresh before selecting industries.'
  }
}
