import type { ChangeEvent, ClipboardEvent } from 'react'
import { describe, expect, it } from 'vitest'

import { isPasted, takeLines } from './pasted'

const changed = (value: string, inputType?: string) =>
  ({ target: { value }, nativeEvent: { inputType } }) as unknown as ChangeEvent<HTMLInputElement>

describe('isPasted', () => {
  it('tells what was put in at once from what was typed', () => {
    expect(isPasted(changed('ss://a', 'insertFromPaste'), '')).toBe(true)
    expect(isPasted(changed('ss://a', 'insertText'), 'ss://')).toBe(false)
    expect(isPasted(changed('ss', 'deleteContentBackward'), 'ss://a')).toBe(false)
  })

  it('takes what the keyboard of a phone puts in for a paste', () => {
    expect(isPasted(changed('ss://YWVzLTEyOC1nY206cHc@a.test:443', 'insertText'), '')).toBe(true)
  })
})

describe('takeLines', () => {
  const paste = (text: string) => {
    const taken: string[] = []
    let stopped = false
    const event = {
      clipboardData: { getData: () => text },
      preventDefault: () => (stopped = true),
    } as unknown as ClipboardEvent
    takeLines(event, (lines) => taken.push(lines))
    return { taken, stopped }
  }

  it('hands on several lines as they are', () => {
    expect(paste('  - a\n  - b\n')).toEqual({ taken: ['  - a\n  - b\n'], stopped: true })
  })

  it('leaves one line to the field', () => {
    expect(paste('a\n')).toEqual({ taken: [], stopped: false })
  })
})
