import { describe, expect, it } from 'vitest'

import { composing } from './keys'

describe('keys for an input method', () => {
  const key = (isComposing: boolean, keyCode: number) => ({ isComposing, keyCode }) as KeyboardEvent

  it('are told from others in every browser', () => {
    expect(composing(key(false, 13))).toBe(false)
    expect(composing(key(true, 13))).toBe(true)
    // Safari, for the Enter that ends the input.
    expect(composing(key(false, 229))).toBe(true)
    expect(composing({ nativeEvent: key(true, 27) } as never)).toBe(true)
    expect(composing({ nativeEvent: key(false, 27) } as never)).toBe(false)
  })
})
