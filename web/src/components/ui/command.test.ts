import { describe, expect, it } from 'vitest'

import { fits } from './command'

describe('a search in a list', () => {
  it('wants every word, and puts first what begins with it', () => {
    expect(fits('🇭🇰 香港 01', '香港 01')).toBe(0.5)
    expect(fits('香港 01', ' 香港')).toBe(1)
    expect(fits('香港 01', '香港 02')).toBe(0)
    expect(fits('DNS', 'dn')).toBe(1)
    expect(fits('随便什么', '')).toBe(1)
  })

  it('goes by the keywords of an item that has some', () => {
    expect(fits('k3x9a7mq2p', '机场', ['主订阅', '机场'])).toBe(1)
    expect(fits('k3x9a7mq2p', 'k3x9', ['主订阅'])).toBe(0)
  })
})
