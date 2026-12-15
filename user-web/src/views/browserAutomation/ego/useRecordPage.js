import { ref } from 'vue'

export function useRecordPage(fetchPage, pageSize = 100) {
  const page = ref(1)
  const total = ref(0)
  const rows = ref([])
  const loading = ref(false)
  const failed = ref(false)
  let latestRequest = 0

  async function load() {
    const request = ++latestRequest
    const requestedPage = page.value
    loading.value = true
    failed.value = false
    try {
      const response = await fetchPage({ page: requestedPage, page_size: pageSize })
      if (request !== latestRequest) return
      const result = response?.data ?? response
      const count = Number(result?.total ?? result?.list?.length ?? 0)
      const lastPage = Math.max(1, Math.ceil(count / pageSize))
      if (requestedPage > lastPage) {
        page.value = lastPage
        return load()
      }
      total.value = count
      rows.value = Array.isArray(result?.list) ? result.list : []
    } catch {
      if (request !== latestRequest) return
      rows.value = []
      failed.value = true
    } finally {
      if (request === latestRequest) loading.value = false
    }
  }

  function changePage(nextPage) {
    if (nextPage === page.value) return
    page.value = nextPage
    rows.value = []
    return load()
  }

  return { page, pageSize, total, rows, loading, failed, load, changePage }
}
