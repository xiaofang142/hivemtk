/**
 * 备份 API 单元测试
 * 验证备份/恢复 API 函数调用入参与返回处理
 */
import { describe, it, expect, vi, beforeEach } from 'vitest'

// hoisted 后可在 vi.mock 工厂中访问
const { request, http } = vi.hoisted(() => {
  const request = vi.fn()
  const http = {
    get: vi.fn(),
    post: vi.fn(),
    put: vi.fn(),
    delete: vi.fn()
  }
  return { request, http }
})
vi.mock('@/utils/request', () => ({ default: request, http }))

import {
  getBackupList,
  getBackupByID,
  createBackup,
  deleteBackup,
  restoreBackup,
  getRestoreList,
  getLastRestore
} from '@/api/backup.js'

describe('备份 API', () => {
  beforeEach(() => {
    request.mockReset()
    request.mockResolvedValue({ code: 'SUCCESS', data: {} })
    http.get.mockReset()
    http.get.mockResolvedValue({ code: 'SUCCESS', data: {} })
    http.post.mockReset()
    http.post.mockResolvedValue({ code: 'SUCCESS', data: {} })
    http.delete.mockReset()
    http.delete.mockResolvedValue({ code: 'SUCCESS', data: {} })
  })

  it('getBackupList 传入分页参数', async () => {
    await getBackupList({ page: 2, page_size: 50 })
    expect(http.get).toHaveBeenCalledWith('/api/backups', { page: 2, page_size: 50 })
  })

  it('getBackupByID 拼接 ID', async () => {
    await getBackupByID(7)
    expect(http.get).toHaveBeenCalledWith('/api/backups/7')
  })

  it('createBackup 提交 JSON body', async () => {
    await createBackup({ backup_name: 'b1', backup_type: 'full' })
    expect(http.post).toHaveBeenCalledWith('/api/backups', { backup_name: 'b1', backup_type: 'full' })
  })

  it('deleteBackup 调用 DELETE', async () => {
    await deleteBackup(99)
    expect(http.delete).toHaveBeenCalledWith('/api/backups/99')
  })

  it('restoreBackup 提交 backup_id', async () => {
    await restoreBackup({ backup_id: 5 })
    expect(http.post).toHaveBeenCalledWith('/api/restore', { backup_id: 5 })
  })

  it('getRestoreList 接受分页参数', async () => {
    await getRestoreList({ page: 1, page_size: 20 })
    expect(http.get).toHaveBeenCalledWith('/api/restore/list', { page: 1, page_size: 20 })
  })

  it('getLastRestore 路径正确', async () => {
    await getLastRestore()
    expect(http.get).toHaveBeenCalledWith('/api/restore/last')
  })

  it('可选请求配置仅在传入时透传', async () => {
    const silent = { _silent: true }
    await getBackupList({ page: 1 }, silent)
    expect(http.get).toHaveBeenLastCalledWith('/api/backups', { page: 1 }, silent)
    await createBackup({ backup_name: 'b2' }, silent)
    expect(http.post).toHaveBeenLastCalledWith('/api/backups', { backup_name: 'b2' }, silent)
    await deleteBackup(99, silent)
    expect(http.delete).toHaveBeenLastCalledWith('/api/backups/99', undefined, silent)
    await restoreBackup({ backup_id: 5 }, silent)
    expect(http.post).toHaveBeenLastCalledWith('/api/restore', { backup_id: 5 }, silent)
    await getRestoreList({ page: 1 }, silent)
    expect(http.get).toHaveBeenLastCalledWith('/api/restore/list', { page: 1 }, silent)
  })
})
