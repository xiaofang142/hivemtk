import { http } from '@/utils/request'

const accountsPath = '/api/wecom/cs-accounts'

export const wecomcsAccountApi = {
  list: () => http.get(accountsPath),
  create: configuration => http.post(accountsPath, configuration),
  update: (id, changes) => http.put(`${accountsPath}/${id}`, changes),
  remove: id => http.delete(`${accountsPath}/${id}`)
}
