import { describe, expect, it } from 'vitest'

import { referencesTo, removeRuleSetRules, renameOutbound, renameRuleSet } from './refs'
import {
  headerTitle,
  insertRules,
  quickRule,
  readRows,
  splitRule,
  withTarget,
  writeRows,
  type RuleRow,
} from './rules'
import {
  describeYamlError,
  edit,
  ensureMap,
  ensureSeq,
  findNamed,
  parseDoc,
  seqOf,
  setValue,
} from './yaml'

const sample = `# 我的配置
mixed-port: 7890
dns:
  nameserver:
    - https://1.1.1.1/dns-query#🚀 节点选择
proxies:
  - {name: hk, type: ss, server: 1.1.1.1, port: 1, cipher: aes-128-gcm, password: x}
proxy-groups:
  - {name: 🚀 节点选择, type: select, proxies: [hk, DIRECT]}
  - name: 自动
    type: url-test
    proxies:
      - 🚀 节点选择
rule-providers:
  ads: {type: inline, behavior: domain, payload: [ads.example]}
rules:
  # 广告
  - RULE-SET,ads,REJECT
  - AND,((RULE-SET,ads),(NETWORK,udp)),REJECT

  # 个人规则
  - DOMAIN-SUFFIX,google.com,🚀 节点选择 # 谷歌
  - MATCH,🚀 节点选择
`

describe('splitRule', () => {
  it('follows Mihomo', () => {
    expect(splitRule('DOMAIN-SUFFIX, a.com ,Proxy,no-resolve')).toEqual({
      type: 'DOMAIN-SUFFIX',
      payload: 'a.com',
      target: 'Proxy',
      params: ['no-resolve'],
    })
    expect(splitRule('AND,((DOMAIN,a.com),(NETWORK,udp)),REJECT')).toMatchObject({
      payload: '((DOMAIN,a.com),(NETWORK,udp))',
      target: 'REJECT',
    })
    expect(splitRule('match,Proxy')).toMatchObject({ type: 'MATCH', target: 'Proxy' })
    expect(withTarget('IP-CIDR,1.1.1.0/24,A,no-resolve', 'B')).toBe(
      'IP-CIDR,1.1.1.0/24,B,no-resolve',
    )
    expect(withTarget('OR,((DOMAIN,a),(DOMAIN,b)),A', 'B')).toBe('OR,((DOMAIN,a),(DOMAIN,b)),B')
  })
})

describe('quickRule', () => {
  it('guesses the rule type', () => {
    expect(quickRule('google.com', 'P')).toBe('DOMAIN-SUFFIX,google.com,P')
    expect(quickRule('https://www.netflix.com/browse', 'P')).toBe('DOMAIN-SUFFIX,netflix.com,P')
    expect(quickRule('1.2.3.4', 'P')).toBe('IP-CIDR,1.2.3.4/32,P,no-resolve')
    expect(quickRule('10.0.0.0/8', 'P')).toBe('IP-CIDR,10.0.0.0/8,P,no-resolve')
    expect(quickRule('2001:db8::1', 'P')).toBe('IP-CIDR6,2001:db8::1/128,P,no-resolve')
    expect(quickRule('geosite:netflix', 'P')).toBe('GEOSITE,netflix,P')
    expect(quickRule('*.example.com', 'P')).toBe('DOMAIN-WILDCARD,*.example.com,P')
    expect(quickRule('openai', 'P')).toBe('DOMAIN-KEYWORD,openai,P')
    expect(quickRule('443', 'P')).toBe('DST-PORT,443,P')
    expect(quickRule('DOMAIN,a.com', 'P')).toBe('DOMAIN,a.com,P')
    expect(quickRule('DOMAIN,a.com,DIRECT', 'P')).toBe('DOMAIN,a.com,DIRECT')
    expect(quickRule('hello world', 'P')).toBeNull()
  })
})

describe('rule rows', () => {
  it('reads comments as section headers', () => {
    const rows = readRows(seqOf(parseDoc(sample), 'rules'))
    expect(rows.map((r) => (r.kind === 'header' ? `# ${r.text}` : r.raw))).toEqual([
      '# 广告',
      'RULE-SET,ads,REJECT',
      'AND,((RULE-SET,ads),(NETWORK,udp)),REJECT',
      '# 个人规则',
      'DOMAIN-SUFFIX,google.com,🚀 节点选择',
      'MATCH,🚀 节点选择',
    ])
    expect(rows.find((r) => r.kind === 'rule' && r.note)).toMatchObject({ note: '谷歌' })
  })

  it('round-trips without changing anything', () => {
    const out = edit(sample, (doc) => {
      const seq = ensureSeq(doc, 'rules')
      writeRows(seq, readRows(seq))
    })
    expect(out).toBe(sample)
  })

  it('keeps headers in place when rules move', () => {
    const out = edit(sample, (doc) => {
      const seq = ensureSeq(doc, 'rules')
      const rows = readRows(seq)
      const added: RuleRow = {
        kind: 'rule',
        id: 'x',
        raw: 'DOMAIN,x.com,DIRECT',
        note: '',
        index: -1,
        node: null,
      }
      rows.splice(4, 0, added)
      writeRows(seq, rows)
    })!
    expect(out).toContain(
      `  # 个人规则\n  - DOMAIN,x.com,DIRECT\n  - DOMAIN-SUFFIX,google.com,🚀 节点选择 # 谷歌`,
    )
    expect(out.startsWith('# 我的配置\nmixed-port: 7890\n')).toBe(true)
  })
})

describe('rule rows: comments', () => {
  const text = `rules:
  # ==== 广告 ====
  # 来自 anti-ad
  - RULE-SET,ads,REJECT
  # - DOMAIN,off.example,REJECT # 先停用

  # 个人规则

  # 工作
  #- DOMAIN-SUFFIX,corp.example,DIRECT
  - DOMAIN,a.com,DIRECT #note

  - DOMAIN,b.com,DIRECT
  - MATCH,DIRECT
  # 末尾
  # - DOMAIN,tail.example,DIRECT

foo: 1
`

  it('reads paragraphs, disabled rules and blank lines', () => {
    const rows = readRows(seqOf(parseDoc(text), 'rules'))
    expect(
      rows.map((r) =>
        r.kind === 'header' ? `# ${r.text}` : `${r.disabled ? 'off ' : ''}${r.raw}`,
      ),
    ).toEqual([
      '# ==== 广告 ====\n来自 anti-ad',
      'RULE-SET,ads,REJECT',
      'off DOMAIN,off.example,REJECT',
      '# 个人规则',
      '# 工作',
      'off DOMAIN-SUFFIX,corp.example,DIRECT',
      'DOMAIN,a.com,DIRECT',
      'DOMAIN,b.com,DIRECT',
      'MATCH,DIRECT',
      '# 末尾',
      'off DOMAIN,tail.example,DIRECT',
    ])
    const off = rows.find((r) => r.kind === 'rule' && r.disabled)
    expect(off).toMatchObject({ note: '先停用', index: -1 })
    expect(
      rows.filter((r) => r.kind === 'rule' && !r.disabled).map((r) => r.kind === 'rule' && r.index),
    ).toEqual([0, 1, 2, 3])
    expect(headerTitle('==== 广告 ====\n来自 anti-ad')).toBe('广告')
  })

  it('round-trips exactly', () => {
    const out = edit(text, (doc) => {
      const seq = ensureSeq(doc, 'rules')
      writeRows(seq, readRows(seq))
    })
    expect(out).toBe(text)
  })

  it('toggles a rule by commenting it out', () => {
    const out = edit(text, (doc) => {
      const seq = ensureSeq(doc, 'rules')
      const rows = readRows(seq).map((r) =>
        r.kind === 'rule' &&
        (r.raw === 'DOMAIN,b.com,DIRECT' || r.raw === 'DOMAIN,off.example,REJECT')
          ? { ...r, disabled: !r.disabled }
          : r,
      )
      writeRows(seq, rows)
    })!
    expect(out).toContain(
      '  - RULE-SET,ads,REJECT\n  - DOMAIN,off.example,REJECT # 先停用\n\n  # 个人规则',
    )
    expect(out).toContain(
      '  - DOMAIN,a.com,DIRECT #note\n\n  # - DOMAIN,b.com,DIRECT\n  - MATCH,DIRECT',
    )
    const again = readRows(seqOf(parseDoc(out), 'rules'))
    expect(again.find((r) => r.kind === 'rule' && r.raw === 'DOMAIN,b.com,DIRECT')).toMatchObject({
      disabled: true,
    })
  })

  it('keeps adjacent headers apart', () => {
    const out = edit('rules:\n  # A\n  - MATCH,DIRECT\n', (doc) => {
      const seq = ensureSeq(doc, 'rules')
      const rows = readRows(seq)
      rows.splice(1, 0, { kind: 'header', id: 'new', text: 'B' })
      writeRows(seq, rows)
    })!
    expect(readRows(seqOf(parseDoc(out), 'rules')).map((r) => r.kind)).toEqual([
      'header',
      'header',
      'rule',
    ])
  })
  it('adds rules at the top or first in a section', () => {
    const base = 'rules:\n  # 局域网\n  - GEOSITE,private,DIRECT\n\n  # 兜底\n  - MATCH,P\n'
    const add = (section: (rows: RuleRow[]) => string | undefined) =>
      edit(base, (doc) => {
        const seq = ensureSeq(doc, 'rules')
        const rows = readRows(seq)
        insertRules(rows, ['DOMAIN,a.com,P', 'DOMAIN,b.com,P'], section(rows))
        writeRows(seq, rows)
      })!
    // On top, apart from the first section so they don't join it.
    expect(add(() => undefined)).toBe(
      'rules:\n  - DOMAIN,a.com,P\n  - DOMAIN,b.com,P\n\n  # 局域网\n  - GEOSITE,private,DIRECT\n\n  # 兜底\n  - MATCH,P\n',
    )
    expect(add((rows) => rows.find((r) => r.kind === 'header' && r.text === '兜底')?.id)).toBe(
      'rules:\n  # 局域网\n  - GEOSITE,private,DIRECT\n\n  # 兜底\n  - DOMAIN,a.com,P\n  - DOMAIN,b.com,P\n  - MATCH,P\n',
    )
    // A section that went away meanwhile: the top.
    expect(add(() => 'h:gone')).toBe(add(() => undefined))
  })
})

describe('structured edits', () => {
  it('keep the formatting of untouched lines', () => {
    const out = edit(sample, (doc) => {
      setValue(doc, findNamed(doc, 'proxy-groups', '自动')!.node, 'interval', 300)
    })!
    const changed = out.split('\n').filter((l) => !sample.split('\n').includes(l))
    expect(changed).toEqual(['    interval: 300'])
  })

  it('insert new sections in Mihomo order', () => {
    const out = edit('mixed-port: 7890\nrules:\n  - MATCH,DIRECT\n', (doc) => {
      ensureMap(doc, 'proxy-providers').set(
        'sub',
        doc.createNode({ type: 'http', url: 'https://x.test' }),
      )
    })!
    expect(out.indexOf('proxy-providers')).toBeLessThan(out.indexOf('rules'))
    expect(out.indexOf('mixed-port')).toBeLessThan(out.indexOf('proxy-providers'))
  })

  it('respects four-space indentation and tight flow maps', () => {
    const text = 'proxy-groups:\n    - {name: A, type: select, proxies: [DIRECT]}\n'
    const out = edit(text, (doc) => {
      ensureSeq(doc, 'rules').add('MATCH,A')
    })!
    expect(out).toContain('    - {name: A, type: select, proxies: [DIRECT]}')
    expect(out).toContain('rules:\n    - MATCH,A')
  })

  it('refuse to edit broken YAML', () => {
    expect(edit('rules: [\n', () => {})).toBeNull()
  })
})

describe('references', () => {
  it('renames a group everywhere', () => {
    const out = edit(sample, (doc) => renameOutbound(doc, '🚀 节点选择', 'Proxy'))!
    expect(out).not.toContain('🚀 节点选择')
    expect(out).toContain('- {name: Proxy, type: select, proxies: [hk, DIRECT]}')
    expect(out).toContain('      - Proxy')
    expect(out).toContain('- DOMAIN-SUFFIX,google.com,Proxy # 谷歌')
    expect(out).toContain('- MATCH,Proxy')
    expect(out).toContain('https://1.1.1.1/dns-query#Proxy')
  })

  it('renames the default selection of select groups', () => {
    const text =
      'proxies:\n  - {name: hk, type: ss}\nproxy-groups:\n  - {name: P, type: select, proxies: [hk, DIRECT], default-selected: hk}\n'
    const out = edit(text, (doc) => renameOutbound(doc, 'hk', 'HK-01'))!
    expect(out).toContain(
      '{name: P, type: select, proxies: [HK-01, DIRECT], default-selected: HK-01}',
    )
  })

  it('lists where a group is used', () => {
    const refs = referencesTo(parseDoc(sample), '🚀 节点选择').map((r) => r.where)
    expect(refs).toEqual([
      '策略组「自动」的成员',
      '规则 #3',
      '规则 #4',
      'DNS 服务器 https://1.1.1.1/dns-query',
    ])
  })

  it('renames rule sets inside logic rules', () => {
    const out = edit(sample, (doc) => renameRuleSet(doc, 'ads', 'ad-block'))!
    expect(out).toContain('  ad-block: {type: inline')
    expect(out).toContain('- RULE-SET,ad-block,REJECT')
    expect(out).toContain('- AND,((RULE-SET,ad-block),(NETWORK,udp)),REJECT')
  })

  it('removing rule-set rules keeps the section header', () => {
    const out = edit(sample, (doc) => removeRuleSetRules(doc, 'ads'))!
    expect(out).toContain('rules:\n  # 广告\n  - AND,((RULE-SET,ads),(NETWORK,udp)),REJECT')
  })
})

describe('yaml errors', () => {
  it('are described in plain Chinese', () => {
    const say = (text: string) => describeYamlError(parseDoc(text).errors[0]!)
    expect(say('a: b: c\n')).toBe('键的位置不对，可能缩进有误')
    expect(say('a:\n\t- x\n')).toBe('不能用 Tab 缩进，请改用空格')
    expect(say('a: 1\na: 2\n')).toBe('同一层里有重复的键')
    expect(say('a: "x\n')).toBe('引号或括号没有闭合')
  })
})
