import { describe, expect, it } from 'vitest'

import { parseDoc } from '@/lib/yaml/doc'

import { without } from './switched'

const doc = parseDoc(`proxies: [{name: 家宽, type: direct}]
proxy-groups:
  - {name: 选择, type: select, proxies: [香港, 家宽]}
  - {name: 备用, type: select, proxies: [家宽], disabled: true}
  - {name: 香港, type: select, proxies: [DIRECT]}
rules:
  - DOMAIN,a.example,香港
  - {rule: "DOMAIN,b.example,香港", disabled: true}
  - name: 分组
    rules: ["DOMAIN,c.example,香港"]
  - SUB-RULE,(NETWORK,udp),香港
  - MATCH,选择
`)

describe('switching an outbound off', () => {
  it('says what does without it', () => {
    expect(without(doc, ['香港'])).toEqual({
      said: '用到它的 2 条规则和 1 个策略组会跳过它',
      stuck: false,
    })
    // A group that is off itself does not miss it.
    expect(without(doc, ['家宽']).said).toBe('用到它的 1 个策略组会跳过它')
    expect(without(doc, ['备用'])).toEqual({ said: '', stuck: false })
    expect(without(doc, [])).toEqual({ said: '', stuck: false })
  })

  it('warns when nothing is left for the other connections', () => {
    expect(without(doc, ['香港', '选择'])).toEqual({
      said: 'MATCH 以它为出口，发布前请改用其他出口',
      stuck: true,
    })
  })
})
