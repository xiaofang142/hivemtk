import { describe, expect, it } from 'vitest'
import { execFileSync } from 'node:child_process'
import { resolve } from 'node:path'

const projectRoot = resolve(process.cwd())

function runStrictExtract() {
  try {
    const stdout = execFileSync(process.execPath, ['scripts/i18n-extract.cjs', '--strict'], {
      cwd: projectRoot,
      encoding: 'utf8',
      stdio: ['ignore', 'pipe', 'pipe'],
    })
    return { status: 0, output: stdout }
  } catch (error) {
    return { status: error.status ?? 1, output: `${error.stdout ?? ''}${error.stderr ?? ''}` }
  }
}

describe('页面调用的翻译键必须存在于语言包', () => {
  it('strict 提取零缺失，避免 $t 引用不存在的键导致界面显示原始键名', () => {
    const { status, output } = runStrictExtract()
    expect(output).not.toContain('总缺失(非基准): 8 keys')
    expect(status).toBe(0)
    expect(output).toContain('总缺失(非基准): 0 keys')
  }, 180000)
})
