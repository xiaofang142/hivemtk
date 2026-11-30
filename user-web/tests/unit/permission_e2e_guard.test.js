/**
 * 静态护栏：permission_system_ui.spec.js 的两个历史回归点。
 *  - F-S140-01：真实管理员密码不得进 stdout/CI 日志（原 :258 打印 pwd=...）。
 *  - F-S140-02：客服越权回归必须真跑，不得因账号缺失被 test.skip 静默跳过；
 *              登录响应的 code 需同时兼容后端 int 0 与 legacy 'SUCCESS'。
 */
import { describe, expect, it } from 'vitest'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'

// 只保留可执行代码（去掉 // 与 /* */ 注释），让「注释里允许写说明」不影响判据。
function stripComments(source) {
  let out = ''
  let i = 0
  let quote = null
  while (i < source.length) {
    const c = source[i]
    const next = source[i + 1]
    if (quote) {
      out += c
      if (c === '\\') { out += next ?? ''; i += 2; continue }
      if (c === quote) quote = null
      i++
      continue
    }
    if (c === '/' && next === '/') {
      while (i < source.length && source[i] !== '\n') i++
      continue
    }
    if (c === '/' && next === '*') {
      i += 2
      while (i < source.length && !(source[i] === '*' && source[i + 1] === '/')) i++
      i += 2
      continue
    }
    if (c === "'" || c === '"' || c === '`') quote = c
    out += c
    i++
  }
  return out
}

function functionBody(source, name) {
  const start = source.indexOf(`function ${name}(`)
  expect(start).toBeGreaterThanOrEqual(0)
  const open = source.indexOf('{', start)
  expect(open).toBeGreaterThanOrEqual(0)
  let depth = 0
  for (let i = open; i < source.length; i++) {
    if (source[i] === '{') depth++
    else if (source[i] === '}') {
      depth--
      if (depth === 0) return source.slice(open, i + 1)
    }
  }
  throw new Error(`${name} 函数体未闭合`)
}

const src = readFileSync(resolve(process.cwd(), 'tests/e2e/permission_system_ui.spec.js'), 'utf8')
const code = stripComments(src)
// 判据字面量拆开写，避免 grep 在 tests/ 里误命中护栏文件本身。
const LEAK_MARKER = 'pwd=' + '${'

describe('permission_system_ui.spec.js 静态护栏', () => {
  it('F-S140-01: 真实管理员密码不得输出到 stdout/CI 日志', () => {
    expect(code).not.toContain(LEAK_MARKER)
    expect(code).not.toContain(LEAK_MARKER + 'adminPassword}')
    // 成功日志只报状态，不报凭据值。
    expect(code).toContain("'✓ admin token 获取成功 (password omitted)'")
  })

  it('F-S140-02a: loginByApi 同时兼容后端 code:0 与 legacy SUCCESS', () => {
    const body = functionBody(code, 'loginByApi')
    expect(body).toContain('code === 0')
    expect(body).toContain("code === 'SUCCESS'")
    expect(body).toContain('data?.data?.token')
  })

  it('F-S140-02b: 客服账号缺失必须硬失败，不得 test.skip 静默跳过', () => {
    expect(code).not.toContain('test.skip(!csUsername')
    const hardFails = code.match(/if\s*\(!csUsername\)[\s\S]{0,160}?throw new Error\([^)]*不能跳过[^)]*\)/g) || []
    // 测试 7 与测试 8 都需要有 csUsername 缺失时的硬失败语义。
    expect(hardFails.length).toBeGreaterThanOrEqual(2)
  })
})
