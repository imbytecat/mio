import { describe, expect, it } from 'vitest'

import { patternParts, togglePattern } from './region-chips'

describe('region chips', () => {
  it('add and remove one expression of a filter', () => {
    expect(patternParts('')).toEqual([])
    expect(togglePattern('', '香港')).toBe('香港')
    expect(togglePattern('香港', '日本')).toBe('香港`日本')
    expect(togglePattern('香港`日本', '香港')).toBe('日本')
    expect(togglePattern('(?i)hk', '日本')).toBe('(?i)hk`日本')
  })
})
