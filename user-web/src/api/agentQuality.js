import { http } from '@/utils/request'

export function getAgentQualityReviews(params = {}) {
  return http.get('/api/agent-quality/reviews', { params })
}

export function submitAgentQualityVerdict(reviewId, data) {
  return http.post(`/api/agent-quality/reviews/${reviewId}/verdicts`, data)
}

export default { getAgentQualityReviews, submitAgentQualityVerdict }
