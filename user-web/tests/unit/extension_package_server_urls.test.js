import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import ElementPlus, { ElMessage } from 'element-plus'
import { settle } from './settle-helper'
import ExtensionPackage from '@/views/bridge/ExtensionPackage.vue'

const bootstrap = vi.hoisted(() => ({ resolved: true, tenantMode: true }))
const http = vi.hoisted(() => ({ get: vi.fn() }))

vi.mock('@/utils/bootstrapState.js', () => ({ getBootstrap: () => bootstrap }))
vi.mock('@/utils/request', () => ({ http }))

const writeClipboard = vi.fn()
const originalClipboard = Object.getOwnPropertyDescriptor(navigator, 'clipboard')
const originalExecCommand = Object.getOwnPropertyDescriptor(document, 'execCommand')

enableAutoUnmount(afterEach)

beforeEach(() => {
  vi.clearAllMocks()
  http.get.mockReset().mockResolvedValue(null)
  bootstrap.resolved = true
  bootstrap.tenantMode = true
  vi.stubEnv('VITE_BRIDGE_ONLINE_SERVER', '')
  writeClipboard.mockReset().mockResolvedValue(undefined)
  Object.defineProperty(navigator, 'clipboard', {
    configurable: true,
    value: { writeText: writeClipboard }
  })
  vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
})

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllEnvs()
  if (originalClipboard) Object.defineProperty(navigator, 'clipboard', originalClipboard)
  else Reflect.deleteProperty(navigator, 'clipboard')
  if (originalExecCommand) Object.defineProperty(document, 'execCommand', originalExecCommand)
  else Reflect.deleteProperty(document, 'execCommand')
})

function mountPackagePage() {
  return mount(ExtensionPackage, { global: { plugins: [ElementPlus] } })
}

function serverAddressRow(wrapper, label) {
  const row = wrapper.findAll('.flex.flex-wrap > span').find((candidate) => candidate.text().startsWith(`${label}：`))
  expect(row, `missing address row: ${label}`).toBeDefined()
  return row
}

describe('extension package server addresses without private extension sources', () => {
  it('displays and copies the localhost address on the Go server default port', async () => {
    const goPorts = readFileSync(resolve(process.cwd(), '../user-server/internal/config/ports.go'), 'utf8')
    const portDeclaration = goPorts.match(/^\s*DefaultListenPort\s*=\s*"(\d+)"\s*$/m)
    expect(portDeclaration, 'Go DefaultListenPort must remain discoverable').not.toBeNull()

    const wrapper = mountPackagePage()
    await settle(wrapper)
    const row = serverAddressRow(wrapper, '本地')
    const displayedUrl = row.get('code').text()
    const localUrl = new URL(displayedUrl)
    expect(localUrl.protocol).toBe('http:')
    expect(localUrl.hostname).toBe('localhost')
    expect(localUrl.port).toBe(portDeclaration[1])
    expect(wrapper.text()).toContain(`默认端口 ${portDeclaration[1]}`)

    await row.get('button').trigger('click')
    await settle(wrapper)
    expect(writeClipboard).toHaveBeenCalledExactlyOnceWith(displayedUrl)
    expect(ElMessage.success).toHaveBeenCalledWith('已复制：' + displayedUrl)
  })

  it('uses and copies the injected online address for SaaS tenants', async () => {
    const onlineUrl = 'https://api.example.test'
    vi.stubEnv('VITE_BRIDGE_ONLINE_SERVER', onlineUrl)
    const wrapper = mountPackagePage()
    await settle(wrapper)

    const row = serverAddressRow(wrapper, '线上（默认）')
    expect(row.get('code').text()).toBe(onlineUrl)
    expect(wrapper.text()).toContain('租户短码必填')
    await row.get('button').trigger('click')
    await settle(wrapper)
    expect(writeClipboard).toHaveBeenCalledExactlyOnceWith(onlineUrl)
  })

  it('falls back to the current origin for SaaS tenants when no online address is injected', async () => {
    const wrapper = mountPackagePage()
    await settle(wrapper)

    expect(serverAddressRow(wrapper, '线上（默认）').get('code').text()).toBe(window.location.origin)
    expect(wrapper.text()).toContain('租户短码必填')
  })

  it('uses the deployment origin in private mode and preserves the clipboard fallback', async () => {
    bootstrap.tenantMode = false
    vi.stubEnv('VITE_BRIDGE_ONLINE_SERVER', 'https://api.example.test')
    writeClipboard.mockRejectedValue(new Error('clipboard unavailable'))
    let copiedValue
    const execCommand = vi.fn(() => {
      copiedValue = document.querySelector('textarea').value
      return true
    })
    Object.defineProperty(document, 'execCommand', { configurable: true, value: execCommand })
    const wrapper = mountPackagePage()
    await settle(wrapper)

    const row = serverAddressRow(wrapper, '本部署地址（默认）')
    expect(row.get('code').text()).toBe(window.location.origin)
    expect(wrapper.text()).not.toContain('线上（默认）')
    expect(wrapper.text()).not.toContain('https://api.example.test')
    expect(wrapper.text()).not.toContain('租户短码必填')
    await row.get('button').trigger('click')
    await settle(wrapper)
    expect(writeClipboard).toHaveBeenCalledExactlyOnceWith(window.location.origin)
    expect(execCommand).toHaveBeenCalledExactlyOnceWith('copy')
    expect(copiedValue).toBe(window.location.origin)
    expect(document.querySelector('textarea')).toBeNull()
    expect(ElMessage.success).toHaveBeenCalledWith('已复制：' + window.location.origin)
  })

  it('keeps deployment addresses until public config resolves the tenant mode', async () => {
    bootstrap.resolved = false
    vi.stubEnv('VITE_BRIDGE_ONLINE_SERVER', 'https://api.example.test')
    let resolveConfig
    const configResponse = new Promise((resolve) => { resolveConfig = resolve })
    http.get.mockImplementation((url) => url === '/api/public/config' ? configResponse : Promise.resolve(null))
    const wrapper = mountPackagePage()
    await settle(wrapper)

    expect(serverAddressRow(wrapper, '本部署地址（默认）').get('code').text()).toBe(window.location.origin)
    expect(wrapper.text()).not.toContain('线上（默认）')
    expect(wrapper.text()).not.toContain('租户短码必填')
    resolveConfig({ data: { tenant_mode: true } })
    await settle(wrapper)
    expect(serverAddressRow(wrapper, '线上（默认）').get('code').text()).toBe('https://api.example.test')
    expect(wrapper.text()).toContain('租户短码必填')
  })

  it('retains deployment addresses if public config cannot resolve tenant mode', async () => {
    bootstrap.resolved = false
    vi.stubEnv('VITE_BRIDGE_ONLINE_SERVER', 'https://api.example.test')
    http.get.mockRejectedValueOnce(new Error('config unavailable'))
    const wrapper = mountPackagePage()
    await settle(wrapper)

    expect(serverAddressRow(wrapper, '本部署地址（默认）').get('code').text()).toBe(window.location.origin)
    expect(wrapper.text()).not.toContain('线上（默认）')
    expect(wrapper.text()).not.toContain('租户短码必填')
  })
})
