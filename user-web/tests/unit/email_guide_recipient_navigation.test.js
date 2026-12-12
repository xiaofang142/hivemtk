import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import ElementPlus from 'element-plus'
import Guide from '@/views/email/Guide.vue'
import emailRoutes from '@/router/modules/email'
import i18n from '@/i18n'
import { settle } from './settle-helper'

let wrapper

afterEach(() => {
  wrapper?.unmount()
  vi.restoreAllMocks()
  document.body.replaceChildren()
})

describe('邮件指南收件人入口', () => {
  it('第二步操作按钮进入已注册的邮件列表以填写收件人', async () => {
    const router = createRouter({ history: createMemoryHistory(), routes: emailRoutes })
    await router.push('/email/guide')
    wrapper = mount(Guide, {
      global: { plugins: [ElementPlus, i18n, router], stubs: { ArrowRight: true } }
    })
    await settle(wrapper)

    const navigation = vi.spyOn(router, 'push')
    await wrapper.findAll('.step-card')[1].get('button').trigger('click')
    await navigation.mock.results[0].value
    await settle(wrapper)

    expect(router.currentRoute.value.name).toBe('Email')
    expect(router.currentRoute.value.path).toBe('/email')
  })
})
