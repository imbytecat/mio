import { expect, it } from 'vitest'

import template from '../../../internal/templates/recommended.yaml?raw'
import { setTop } from './config'
import { RECOMMENDED, recommendedDns } from './dns'
import { edit } from './yaml/doc'

it('recommends what the template has', () => {
  expect(template).toContain(`\n${RECOMMENDED}\n`)
  const config = 'mode: rule # mine\n\nrules: [MATCH,DIRECT]\n'
  const got = edit(config, (doc) => setTop(doc, 'dns', recommendedDns()))
  expect(got).toContain('mode: rule # mine\n')
  expect(got).toContain(RECOMMENDED.replaceAll(/\[ | \]/g, (at) => at.trim()))
})
