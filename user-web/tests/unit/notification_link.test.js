import { describe, expect, it } from 'vitest'
import { internalNotificationRoute } from '@/utils/notificationLink'

const origin = 'https://work.xapptool.cn'

describe('notification internal route resolution', () => {
  it('resolves same-origin absolute hash links as SPA routes', () => {
    expect(internalNotificationRoute('https://work.xapptool.cn/#/supply-chain/notifications/n/recipients/1', origin))
      .toBe('/supply-chain/notifications/n/recipients/1')
  })
  it('keeps relative internal routes and rejects external or protocol-relative links', () => {
    expect(internalNotificationRoute('#/supply-chain/notifications/n/recipients/1', origin))
      .toBe('/supply-chain/notifications/n/recipients/1')
    expect(internalNotificationRoute('/customer360/list?id=c', origin)).toBe('/customer360/list?id=c')
    expect(internalNotificationRoute('https://evil.example/#/x', origin)).toBe('')
    expect(internalNotificationRoute('//evil.example/#/x', origin)).toBe('')
  })
})
