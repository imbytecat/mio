import { expect, it } from 'vitest'

import neutral from '../../../internal/profile/neutral.go?raw'
import template from '../../../internal/templates/recommended.yaml?raw'
import { edit, setTop } from './config'
import { DNS_DEFAULTS, RECOMMENDED, recommendedDns } from './dns'

it('shows the defaults of the server', () => {
  const listOf = (name: string) => {
    const [, items = ''] = new RegExp(`${name}\\s*= \\[\\]string\\{(.*)\\}`).exec(neutral) ?? []
    return items.split(', ').map((item) => item.slice(1, -1))
  }
  expect(DNS_DEFAULTS).toEqual({
    nameserver: listOf('defaultNameserver'),
    bootstrap: listOf('defaultBootstrap'),
    fakeIPFilter: listOf('defaultFakeIPFilter'),
  })
})

it('recommends what the template has', () => {
  expect(template).toContain(`\n${RECOMMENDED}\n`)
  const config = 'mode: rule # mine\n\nrules: [MATCH,DIRECT]\n'
  const got = edit(config, (doc) => setTop(doc, 'dns', recommendedDns()))
  expect(got).toContain('mode: rule # mine\n')
  expect(got).toContain(RECOMMENDED.replaceAll(/\[ | \]/g, (at) => at.trim()))
})
