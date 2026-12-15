import { http } from '@/utils/request'

const base = '/api/companies'

export const companyApi = {
  listCompanies(params = {}) {
    return http.get(base, params)
  },
  getCompany(id) {
    return http.get(`${base}/${id}`)
  },
  createCompany(data) {
    return http.post(base, data)
  },
  updateCompany(id, data) {
    return http.put(`${base}/${id}`, data)
  },
  deleteCompany(id) {
    return http.delete(`${base}/${id}`)
  },
  listCompanyRelations(companyId) {
    return http.get(`${base}/${companyId}/relations`)
  },
  listCustomerRelations(customerId) {
    return http.get(`/api/customers/${encodeURIComponent(customerId)}/company-relations`)
  },
  upsertCustomerRelation(customerId, data) {
    return http.post(`/api/customers/${encodeURIComponent(customerId)}/company-relations`, data)
  },
  deleteCustomerRelation(customerId, relationId) {
    return http.delete(`/api/customers/${encodeURIComponent(customerId)}/company-relations/${relationId}`)
  }
}

export default companyApi
