import { describe, expect, it } from 'vitest'
import { spawnSync } from 'node:child_process'
import { resolve } from 'node:path'

describe('UX 旅程旧清理参数', () => {
  it('在读取凭据或启动浏览器之前明确拒绝未实现的自动清理', () => {
    const result = spawnSync(process.execPath, [resolve('scripts/e2e/ux_journey.mjs'), '--cleanup'], {
      env: { ...process.env, ADMIN_USER: '', ADMIN_PASS: '' },
      encoding: 'utf8',
      timeout: 10000
    })
    expect(result.error).toBeUndefined()
    expect(result.status).toBe(1)
    expect(result.stderr).toContain('--cleanup 不支持自动 UI 清理')
    expect(result.stderr).toContain('ego-browser')
    expect(result.stderr).not.toContain('ADMIN_USER / ADMIN_PASS 未设置')
  })
})
