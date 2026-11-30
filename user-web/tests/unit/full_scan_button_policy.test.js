/**
 * 静态护栏：scripts/full_scan.mjs 的破坏性动作守卫（T-P1-0305 / F-S143-02）。
 *
 * 背景：第二阶段点击循环曾回退成「force 点前三个按钮」，会让删除/重置等
 * 危险操作在无人确认的情况下被触发。源码现已改为 classifyButton + clickPolicy：
 * danger 默认拒绝、需 --allow-destructive + --allow-label 双放行；write 需
 * --allow-write；候选只取 policy.allowed。这里只做纯静态判据——
 * full_scan.mjs 顶层会校验环境变量并启动 chromium，import 它不可行，
 * 因此不为测试改动生产导出。
 */
import { describe, expect, it } from 'vitest'
import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

// 只保留可执行代码（去掉 // 与 /* */ 注释），让「注释里允许写 force 说明」不影响判据。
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

// 抽取 function name(...) { ... } 的函数体（含大括号）。
function functionBody(source, name) {
  const start = source.indexOf(`function ${name}(`)
  expect(start).toBeGreaterThanOrEqual(0)
  const open = source.indexOf('{', start)
  expect(open).toBeGreaterThanOrEqual(0)
  return braceBlock(source, open)
}

// 抽取 `if (condition) { ... }` 的分支体（含大括号）。
function ifBranchBody(source, condition) {
  const marker = `if (${condition}) {`
  const start = source.indexOf(marker)
  expect(start).toBeGreaterThanOrEqual(0)
  return braceBlock(source, start + marker.length - 1)
}

function braceBlock(source, open) {
  let depth = 0
  for (let i = open; i < source.length; i++) {
    if (source[i] === '{') depth++
    else if (source[i] === '}') {
      depth--
      if (depth === 0) return source.slice(open, i + 1)
    }
  }
  throw new Error('代码块未闭合')
}

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), '../..')
const code = stripComments(readFileSync(resolve(repoRoot, 'scripts/full_scan.mjs'), 'utf8'))

describe('full_scan.mjs 破坏性动作守卫（静态）', () => {
  it('存在 DANGER/WRITE 模式表与 classifyButton / clickPolicy', () => {
    expect(code).toMatch(/\bDANGER_PATTERNS\s*=/)
    expect(code).toMatch(/\bWRITE_PATTERNS\s*=/)
    expect(code).toMatch(/\bfunction\s+classifyButton\s*\(/)
    expect(code).toMatch(/\bfunction\s+clickPolicy\s*\(/)
  })

  it('classifyButton 先判 danger 再判 write 再判 read（危险动词不能被读/写抢走）', () => {
    const body = functionBody(code, 'classifyButton')
    const danger = body.indexOf('DANGER_PATTERNS')
    const write = body.indexOf('WRITE_PATTERNS')
    const read = body.indexOf('READ_PATTERNS')
    expect(danger).toBeGreaterThanOrEqual(0)
    expect(write).toBeGreaterThan(danger)
    expect(read).toBeGreaterThan(write)
  })

  it('clickPolicy 的 danger 分支保留两道拒绝（!ALLOW_DESTRUCTIVE 与 !allowlisted）', () => {
    const danger = ifBranchBody(code, "kind === 'danger'")
    // 两道门各自必须落到 allowed: false；[^\n;] 防止跨行误命中下一道门。
    expect(danger).toMatch(/!\s*ALLOW_DESTRUCTIVE[^\n;]*?allowed\s*:\s*false/)
    expect(danger).toMatch(/!\s*allowlisted[^\n;]*?allowed\s*:\s*false/)
    // 双放行后仍需能真正放行，否则守卫变成「一律拒绝」的假绿。
    expect(danger).toMatch(/allowed\s*:\s*true/)
  })

  it('clickPolicy 的 write 分支受 ALLOW_WRITE 门控制', () => {
    const write = ifBranchBody(code, "kind === 'write'")
    expect(write).toMatch(/ALLOW_WRITE/)
    expect(write).toMatch(/allowed\s*:\s*true/)
    expect(write).toMatch(/allowed\s*:\s*false/)
  })

  it('活码中不得出现 force: true（注释里的说明允许）', () => {
    expect(code).not.toMatch(/\bforce\s*:\s*true\b/i)
  })

  it('点击候选只来自 policy.allowed 过滤后的 allowed 列表', () => {
    expect(code).toMatch(/\bcandidates\.filter\s*\(\s*\w+\s*=>\s*\w+\.policy\.allowed\s*\)/)
    expect(code).toMatch(/for\s*\(\s*const\s+\w+\s+of\s+allowed\s*\)/)
  })
})
