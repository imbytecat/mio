import { expect, it } from 'vitest'

import { parseDoc } from './doc'
import { asBool } from './values'

it('reads what a switch says like the server', () => {
  const said = (value: string) => asBool(parseDoc(`v: ${value}`).get('v', true))
  for (const on of ['true', 'True', 'yes', 'Y', '"on"', '1', "'1'", '2'])
    expect(said(on)).toBe(true)
  for (const off of ['false', 'FALSE', 'no', 'n', "'off'", '0', '"0"'])
    expect(said(off)).toBe(false)
  for (const none of ['', '~', 'maybe', "'2'", '[true]', '{a: true}'])
    expect(said(none)).toBeUndefined()
})
