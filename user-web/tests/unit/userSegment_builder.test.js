import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { http } from '@/utils/request'
import Builder from '@/views/userSegment/Builder.vue'
import { settle } from './settle-helper'

vi.mock('@/utils/request', () => ({ http: { get: vi.fn(), post: vi.fn() } }))
enableAutoUnmount(afterEach)

afterEach(() => {
  expect(http.get).not.toHaveBeenCalled()
  expect(http.post).not.toHaveBeenCalled()
})

async function mountBuilder() {
  const builder = mount(Builder, {
    global: { plugins: [ElementPlus], stubs: { ElRadioGroup: true } }
  })
  await settle(builder)
  return builder
}

describe('分层规则构建', () => {
  it('说明如何用按钮添加规则，只预览条件组合，不显示命中人数', async () => {
    const builder = await mountBuilder()
    expect.soft(builder.text()).not.toMatch(/拖拽|命中客户数|SQL 预览/)
    expect.soft(builder.get('.card-header').text()).toContain('按钮添加')
    expect.soft(builder.text()).toContain('规则预览')
    expect.soft(builder.text()).toContain('不执行查询')
    expect(builder.get('pre').text()).toBe("(last_order_at > '30d' AND lifetime_value >= '1000')")
  })

  it('忽略空分组和未填完的条件，清空规则后显示空状态', async () => {
    const builder = await mountBuilder()
    const group = builder.get('.rule-group')
    await group.get('button:nth-of-type(2)').trigger('click')
    await group.get('button:nth-of-type(3)').trigger('click')
    const firstCondition = builder.get('.rule-condition')
    await firstCondition.get('input[placeholder^="字段"]').setValue('  ')
    await settle(builder)
    expect.soft(builder.get('pre').text()).toBe("(lifetime_value >= '1000')")

    await firstCondition.get('input[placeholder^="值"]').setValue('   ')
    await firstCondition.get('input[placeholder^="字段"]').setValue('city')
    await settle(builder)
    expect.soft(builder.get('pre').text()).toBe("(lifetime_value >= '1000')")

    await group.get('button:last-child').trigger('click')
    await settle(builder)
    expect(builder.get('.rule-preview').text()).toContain('暂无完整条件')
  })

  it('仅在 IN 预览中按逗号拆分并逐项引用，保留输入框中的原值', async () => {
    const builder = await mountBuilder()
    const condition = builder.get('.rule-condition')
    const operator = condition.getComponent({ name: 'ElSelect' })
    const value = condition.get('input[placeholder^="值"]')
    await condition.get('input[placeholder^="字段"]').setValue(' name ')
    await operator.setValue('in')
    const names = " 张三, , O'Neil，0, "
    await value.setValue(names)
    await settle(builder)
    expect.soft(value.attributes('placeholder')).toContain('逗号')
    expect.soft(builder.get('pre').text()).toBe("(name IN ('张三', 'O''Neil', '0') AND lifetime_value >= '1000')")
    expect(value.element.value).toBe(names)

    await value.setValue(' , ， ')
    await settle(builder)
    expect.soft(builder.get('pre').text()).toBe("(lifetime_value >= '1000')")

    await operator.setValue('=')
    await value.setValue("O'Neil, Jr.")
    await settle(builder)
    expect(value.attributes('placeholder')).not.toContain('逗号')
    expect(builder.get('pre').text()).toBe("(name = 'O''Neil, Jr.' AND lifetime_value >= '1000')")
  })
})
