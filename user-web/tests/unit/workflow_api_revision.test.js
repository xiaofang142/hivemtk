import { beforeEach, describe, expect, it, vi } from 'vitest'
import { workflowOrchestratorApi } from '@/api/workflowOrchestrator'

const http = vi.hoisted(() => ({ put: vi.fn(), post: vi.fn() }))
vi.mock('@/utils/request', () => ({ http }))

beforeEach(() => vi.resetAllMocks())

describe('工作流原子修订请求', () => {
  it('更新保留显式初始修订0及画布，成功空数据不伪造版本对象', async () => {
    const payload = { expected_revision: 0, definition: { nodes: [{ id: 'start', type: 'trigger' }], edges: [] }, changelog: '初版' }
    http.put.mockResolvedValueOnce(null)
    expect(await workflowOrchestratorApi.updateVersion(11, payload)).toBe(null)
    expect(http.put).toHaveBeenCalledExactlyOnceWith('/api/workflows/versions/11', payload, undefined)
    expect(payload.expected_revision).toBe(0)
  })

  it('发布必须把显式初始修订0放入JSON请求体', async () => {
    http.post.mockResolvedValueOnce(null)
    await workflowOrchestratorApi.publishVersion(11, { expected_revision: 0 })
    expect(http.post).toHaveBeenCalledExactlyOnceWith('/api/workflows/versions/11/publish', { expected_revision: 0 }, undefined)
  })

  it.each(['updateVersion', 'publishVersion'])('%s 409冲突原样交给调用者处理，不自动换修订号重试', async operation => {
    const conflict = Object.assign(new Error('草稿已变更'), { status: 409, bizCode: 'WORKFLOW_STATE_CONFLICT_8301' })
    const request = operation === 'updateVersion' ? http.put : http.post
    request.mockRejectedValueOnce(conflict)
    await expect(workflowOrchestratorApi[operation](11, { expected_revision: 4 })).rejects.toBe(conflict)
    expect(request).toHaveBeenCalledTimes(1)
  })
})
