import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { createI18n } from 'vue-i18n'
import DouyinCardPreview from '@/components/DouyinCardPreview.vue'
import KuaishouCardPreview from '@/components/KuaishouCardPreview.vue'
import TikTokCardPreview from '@/components/TikTokCardPreview.vue'
import XiaohongshuCardPreview from '@/components/XiaohongshuCardPreview.vue'
import zh from '@/i18n/locales/zh.json'
import { settle } from './settle-helper'

it('TikTok 预览跟随表单描述和图片更新，清空后不再展示旧内容', async () => {
  const wrapper = mount(TikTokCardPreview, {
    props: { cardData: { title: '标题', description: '<b>描述</b>', image_url: '/first.png' } },
    global: { plugins: [ElementPlus] },
  })
  try {
    expect(wrapper.get('p').text()).toBe('<b>描述</b>')
    expect(wrapper.find('b').exists()).toBe(false)
    expect(wrapper.get('img').attributes('src')).toBe('/first.png')
    await wrapper.setProps({ cardData: { description: '修改后', image_url: '/second.png' } })
    expect(wrapper.get('p').text()).toBe('修改后')
    expect(wrapper.get('img').attributes('src')).toBe('/second.png')
    await wrapper.setProps({ cardData: { description: '', image_url: '' } })
    expect(wrapper.get('p').text()).toBe('这里是内容预览...')
    expect(wrapper.find('img').exists()).toBe(false)
    expect(wrapper.emitted('view')).toBeUndefined()
  } finally {
    wrapper.unmount()
  }
})

describe.each([
  ['抖音', DouyinCardPreview, ['view']],
  ['快手', KuaishouCardPreview, ['view', 'like', 'share']],
  ['小红书', XiaohongshuCardPreview, ['view']],
])('%s卡片预览绑定兼容', (_channel, component, events) => {
  it('保留文字、图片、属性更新及模式切换，不新增业务事件', async () => {
    const wrapper = mount(component, {
      props: { cardData: { title: '<b>合成标题</b>', description: '合成描述', image_url: '/fixture-card.png' } },
      global: { plugins: [ElementPlus, createI18n({ legacy: false, locale: 'zh', messages: { zh } })] },
    })
    try {
      await settle(wrapper)
      expect(wrapper.get('.card-title').text()).toBe('<b>合成标题</b>')
      expect(wrapper.find('.card-title b').exists()).toBe(false)
      expect(wrapper.get('.card-description').text()).toBe('合成描述')
      expect(wrapper.findComponent({ name: 'ElImage' }).props('src')).toBe('/fixture-card.png')
      expect(wrapper.vm.$options.emits).toEqual(events)
      expect(wrapper.get('.preview-container').classes()).not.toContain('preview-mode')

      await wrapper.get('[role="switch"]').trigger('click')
      await settle(wrapper)
      expect(wrapper.get('.preview-container').classes()).toContain('preview-mode')
      expect(wrapper.emitted('view')).toBeUndefined()
      expect(wrapper.emitted('like')).toBeUndefined()
      expect(wrapper.emitted('share')).toBeUndefined()

      await wrapper.setProps({ cardData: { title: '更新标题', description: '更新描述' } })
      await settle(wrapper)
      expect(wrapper.get('.card-title').text()).toBe('更新标题')
      expect(wrapper.get('.card-description').text()).toBe('更新描述')
      expect(wrapper.findComponent({ name: 'ElImage' }).exists()).toBe(false)
      await wrapper.get('[role="switch"]').trigger('click')
      await settle(wrapper)
      expect(wrapper.get('.preview-container').classes()).not.toContain('preview-mode')
    } finally {
      wrapper.unmount()
    }
  })
})
