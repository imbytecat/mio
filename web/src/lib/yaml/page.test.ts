import { describe, expect, it } from 'vitest'
import { isCollection, isMap, isPair, isScalar, Scalar, type YAMLMap, type YAMLSeq } from 'yaml'

import { seqOf, setTop } from '../config'
import { type Doc, type Edit, edit, edited, parseDoc, root } from './doc'
import { anew, writePage } from './page'
import { change, random } from './random'
import { move, setScalar, setValue } from './values'

const config = `# 家里用的
mixed-port:   7890      # 端口
mode: rule


dns:
    enable:   true
    nameserver:
        - 223.5.5.5     # 阿里
        - 119.29.29.29  # 腾讯


    fallback: [ 1.1.1.1,  8.8.8.8 ]
proxy-groups:
- { name: 选择, type: select,   proxies: [自动, DIRECT] }
-   name: 自动
    type: url-test
    include-all:  true
- name: 视频     # 流媒体
  type: select
  proxies:
  - 选择
  -   自动     # 默认
rules:
  # ---- 广告 ----
  - DOMAIN-SUFFIX,ads.example,REJECT     # 广告
  - "DOMAIN,b.example,选择"              # 工作
  - MATCH,选择
`

/** The lines of a text that another one does not have. */
const lost = (from: string, to: string) => {
  const has = to.split('\n')
  return from.split('\n').filter((line) => {
    const at = has.indexOf(line)
    if (at >= 0) has.splice(at, 1)
    return at < 0
  })
}

/**
 * What an edit makes of a text when nothing stays as it is written. Null where only the library's
 * own way to write it is right.
 */
function rewrite(text: string, fn: Edit): string | null {
  const now = edited(text, fn, true)
  if (!now) return null
  const out = writePage(anew(now.page), now.top)
  return JSON.stringify(parseDoc(out)) === JSON.stringify(now.values) ? out : null
}

describe('an edit', () => {
  const group = (d: Doc, i: number) => seqOf(d, 'proxy-groups')!.items[i] as YAMLMap

  it('leaves a text as it is when it does nothing', () => {
    expect(edit(config, () => {})).toBe(config)
    expect(rewrite(config, () => {})).not.toBe(config)
    for (const text of ['', '# only this\n', '---\nmode: rule\n', 'a: 1\n\n\n# end\n', '{a: 1}\n'])
      expect(edit(text, () => {})).toBe(text)
    expect(edit('mode: rule', () => {})).toBe('mode: rule\n')
  })

  it('goes for texts with line ends of Windows and blank lines at the end too', () => {
    const change = (d: Doc) => setValue(d, group(d, 2), 'type', 'fallback')
    const changed = config.replace('流媒体\n  type: select', '流媒体\n  type: fallback')
    const windows = config.replaceAll('\n', '\r\n')
    expect(edit(windows, change)).toBe(changed)
    expect(rewrite(windows, change)).toBe(rewrite(config, change))
    for (const end of ['\n', '\n\n  \n', '   ']) {
      expect(edit(config + end, () => {})).toBe(config + end.replace(/ $/, '$&\n'))
      expect(edit(config + end, change)).toBe(changed + end.replace(/ $/, '$&\n'))
    }
    // Here they are part of a text, and stay with it.
    const kept = 'a:   1\nb: |+\n  text\n\n\n'
    expect(edit(kept, () => {})).toBe(kept)
    expect(edit(kept, (d) => d.set('a', 2))).toBe(kept.replace('a:   1', 'a: 2'))
    const more = edit(kept, (d) => d.set('c', 3))!
    expect(parseDoc(more).toJSON()).toEqual({ a: 1, b: 'text\n\n\n', c: 3 })
    // Nothing is left to have blank lines below it.
    expect(edit('a: 1\n\n', (d) => d.delete('a'))).toBe('')
  })

  it('writes only the entry it is about anew', () => {
    const mode = edit(config, (d) => setValue(d, root(d), 'mode', 'global'))!
    expect(mode).toBe(config.replace('mode: rule', 'mode: global'))

    const rule = edit(config, (d) => {
      seqOf(d, 'rules')!.items[1] = new Scalar('DOMAIN,c.example,选择')
    })!
    expect(rule).toBe(config.replace(/ {2}- "DOMAIN.*/, '  - DOMAIN,c.example,选择'))

    // In the style of the section it is in.
    const server = edit(config, (d) => (d.getIn(['dns', 'nameserver']) as YAMLSeq).add('1.0.0.1'))!
    expect(server).toBe(config.replace('# 腾讯\n', '# 腾讯\n        - 1.0.0.1\n'))
    const member = edit(config, (d) => (group(d, 2).get('proxies') as YAMLSeq).add('DIRECT'))!
    expect(member).toBe(config.replace('# 默认\n', '# 默认\n  - DIRECT\n'))
    const type = edit(config, (d) => setValue(d, group(d, 2), 'type', 'fallback'))!
    expect(type).toBe(config.replace('流媒体\n  type: select', '流媒体\n  type: fallback'))
  })

  it('moves and removes entries as they are written', () => {
    const moved = edit(config, (d) => move(seqOf(d, 'proxy-groups')!.items, 2, 0))!
    expect(lost(config, moved)).toEqual([])
    expect(moved).toContain('proxy-groups:\n- name: 视频     # 流媒体\n')

    const gone = edit(config, (d) => seqOf(d, 'rules')!.items.splice(1, 1))!
    expect(gone).toBe(config.replace(/ {2}- "DOMAIN.*\n/, ''))
  })

  it('leaves what is above a changed entry as it is written', () => {
    const set = (text: string, path: string[], value: unknown) =>
      edit(text, (d) => {
        const at = path.slice(0, -1)
        setValue(d, (at.length > 0 ? d.getIn(at) : d.contents) as YAMLMap, path.at(-1)!, value)
      })
    const comments = 'dns:\n  nameserver:\n  # - gone\n  enable: true\n'
    expect(set(comments, ['dns', 'enable'], false)).toBe(comments.replace('true', 'false'))
    const gaps = 'mode: rule\n\n\nipv6: true\n'
    expect(set(gaps, ['ipv6'], false)).toBe(gaps.replace('true', 'false'))
  })

  it('goes on in the column a list is in, whatever that of the others is', () => {
    const text = `dns:
  nameserver:
    - 1.1.1.1
proxy-groups:
  - name: G
    proxies:
    - DIRECT
    - REJECT
rules:
- MATCH,G
`
    const add = (path: (string | number)[]) =>
      edit(text, (d) => (d.getIn(path) as YAMLSeq).add('new'))
    expect(add(['proxy-groups', 0, 'proxies'])).toBe(text.replace('REJECT\n', '$&    - new\n'))
    expect(add(['dns', 'nameserver'])).toBe(text.replace('1.1.1.1\n', '$&    - new\n'))
    expect(add(['rules'])).toBe(`${text}- new\n`)
  })

  it('removes the last entry of a list with a blank line below its key', () => {
    const text = `dns:
  nameserver:

    - 1.1.1.1

rules:
- MATCH,DIRECT

hosts:
  a:   1.2.3.4
`
    const out = edit(text, (d) => (d.getIn(['dns', 'nameserver']) as YAMLSeq).items.pop())
    expect(out).toBe(text.replace('nameserver:\n\n    - 1.1.1.1\n', 'nameserver: []\n'))
    const without = edit(text, (d) => d.delete('rules'))
    expect(without).toBe(text.replace('rules:\n- MATCH,DIRECT\n\n', ''))
  })

  it('has spaces inside of brackets where most of them do', () => {
    const add = (text: string) =>
      edit(text, (d) => (d.getIn(['g', 0, 'p']) as YAMLSeq).add('new'))?.split('\n')[1]
    // Of each kind on their own, as they are in the section.
    expect(add('g:\n  - { n: a, p: [x, y] }\n')).toBe('  - { n: a, p: [x, y, new] }')
    expect(add('g:\n  - {n: a, p: [ x, y ]}\n')).toBe('  - {n: a, p: [ x, y, new ]}')
    expect(add('g:\n  - { n: a, p: [ x ] }\nh: {a: [b], c: [d]}\n')).toBe(
      '  - { n: a, p: [ x, new ] }',
    )
    // Then as in the rest, and at last like the others.
    const list = (rest: string) =>
      edit(`g: { a: 1 }\n${rest}`, (d) => setValue(d, d.get('g') as YAMLMap, 'l', ['x']))
    expect(list('h: [ b ]\n')).toContain('g: { a: 1, l: [ x ] }')
    expect(list('h: [b]\n')).toContain('g: { a: 1, l: [x] }')
    expect(list('')).toContain('g: { a: 1, l: [ x ] }')
  })

  it('adds a section in the style of the others', () => {
    const out = edit(config, (d) => setTop(d, 'tun', d.createNode({ stack: ['a'] })))!
    expect(lost(config, out)).toEqual([])
    expect(out).toContain('tun:\n    stack:\n        - a\n')
  })

  it('keeps comments in the column they share, or else as far apart as they were', () => {
    const text = `dns:              # 解析
  enable: true    # 总开关
  ipv6: false # 没有
  nameserver:
    - 1.1.1.1       # 主
        # 更多见说明
`
    const set = (key: string, value: unknown) =>
      edit(text, (d) => setValue(d, d.get('dns') as YAMLMap, key, value))
    expect(set('enable', false)).toBe(text.replace('true  ', 'false '))
    expect(set('ipv6', true)).toBe(text.replace('false', 'true'))
    const longer = edit(text, (d) => {
      setScalar((d.getIn(['dns', 'nameserver']) as YAMLSeq).items[0] as Scalar, '223.5.5.5#出口')
    })
    expect(longer).toBe(text.replace('1.1.1.1 ', '223.5.5.5#出口 '))
    // A flag is one character more than it looks.
    const flag = 'a: 🇭🇰 香港    # 常用\nb: 1        # 其他\n'
    expect(edit(flag, (d) => d.set('a', '香港'))).toBe('a: 香港       # 常用\nb: 1        # 其他\n')
  })

  it('leaves a comment below a list to the key it is above', () => {
    for (const pad of ['', '  ']) {
      const text = `dns:
  nameserver:
  ${pad}- 1.1.1.1
  # 是否启用
  enable: true
`
      const nameserver = (d: Doc) => d.getIn(['dns', 'nameserver']) as YAMLSeq
      expect(edit(text, (d) => nameserver(d).items.pop())).toBe(text.replace(/:\n +- 1.*/, ': []'))
      expect(edit(text, (d) => d.deleteIn(['dns', 'nameserver']))).toBe(
        text.replace(/ {2}nameserver.*\n.*\n/, ''),
      )
    }
  })

  it('writes brackets over several lines as lines once something in them changes', () => {
    const text = `x: 1
g:
  - name: A
    proxies: [
      HK,
      "J P"
    ]
  - {name: B, proxies: [
      HK
    ]}
`
    const add = (i: number) =>
      edit(text, (d) => ((d.get('g') as YAMLSeq).items[i] as YAMLMap).set('hidden', true))
    expect(add(0)).toBe(text.replace('    ]\n', '$&    hidden: true\n'))
    expect(add(1)).toBe(
      text.replace(/- \{name: B[^]*/, '- name: B\n    proxies:\n      - HK\n    hidden: true\n'),
    )
    const member = edit(text, (d) => (d.getIn(['g', 0, 'proxies']) as YAMLSeq).add('DIRECT'))
    expect(member).toBe(
      text.replace(/ \[\n {6}HK[^\]]*\]/, '\n      - HK\n      - "J P"\n      - DIRECT'),
    )
  })

  it('gives the sections of a config in brackets lines of their own', () => {
    const json = '{"mode": "rule", "rules": ["MATCH,DIRECT"], "dns": {"enable": true}}'
    expect(edit(json, (d) => (d.get('rules') as YAMLSeq).items.unshift('DOMAIN,a.test,DIRECT')))
      .toBe(`"mode": "rule"
"rules":
  - DOMAIN,a.test,DIRECT
  - "MATCH,DIRECT"
"dns":
  "enable": true
`)
  })

  it('escapes what the server would read as something else', () => {
    const set = (value: string, inline: boolean) => {
      const text = inline ? 'a: [x]\n' : 'a:\n  - x\n'
      const out = edit(text, (d) => (d.get('a') as YAMLSeq).items.splice(0, 1, new Scalar(value)))!
      expect(parseDoc(out).toJSON()).toEqual({ a: [value] })
      return out.replace(/^a:(?: \[|\n {2}- )([^]*?)\]?\n$/, '$1')
    }
    for (const c of ['\x7f', '\x85', '\x9f', '\u2028', '\u2029', '\ufeff', '\ufffe']) {
      const written = `"a\\u${c.charCodeAt(0).toString(16).padStart(4, '0')}b"`
      for (const inline of [true, false]) expect(set(`a${c}b`, inline)).toBe(written)
    }
    // In brackets, an address may end at its question mark.
    const url = 'https://dns.example/q?a=1'
    expect(set(url, false)).toBe(url)
    expect(set(url, true)).toBe(`"${url}"`)
    expect(set('🇭🇰 香港', true)).toBe('🇭🇰 香港')
    expect(set('a\nb', false)).toBe('|-\n    a\n    b')
    expect(set('a\nb', true)).toBe('"a\\nb"')
    expect(set('a\n\n  b\n', false)).toBe('|\n    a\n\n      b')
    // Nor may it start with a colon there.
    for (const address of ['::1', ':7890']) {
      expect(set(address, false)).toBe(address)
      expect(set(address, true)).toBe(`"${address}"`)
    }
    // Texts that YAML 1.1 has something else for, which the server still reads some of.
    for (const text of ['1_000', '0443', '2024-01-01', '1:20', 'no', 'y', '~', '1', 'true', ''])
      for (const inline of [true, false]) expect(set(text, inline)).toBe(`"${text}"`)
    // Texts that start with a blank, or have lines of nothing else, are read in more than one way.
    for (const text of [' a\nb', '\n a', 'a\n \nb', '\n', 'a\r\nb'])
      expect(set(text, false)).toBe(JSON.stringify(text))
    expect(set('\na', false)).toBe('|-\n\n    a')
  })

  it('sets a value whatever was there', () => {
    const values = ['1', 1, '', ' ', 'x', 'null', null, true, 'true', 'a\nb', '0443', '#', 1.5]
    for (const old of ['1', '"1"', "'x'", 'x', '~', 'true', '0443', '""', '|\n    a\n    b'])
      for (const value of values) {
        const out = edit(`a:\n  - ${old}\nb: 1\n`, (d) =>
          setScalar((d.get('a') as YAMLSeq).items[0] as Scalar, value),
        )
        expect(parseDoc(out!).toJSON(), `${value} over ${old}`).toEqual({ a: [value], b: 1 })
      }
  })

  it('leaves a merge key one', () => {
    const text = 'base: &base\n  type: select\ngroups:\n  - <<: *base\n    name: A\n'
    const named = edit(text, (d) => d.setIn(['groups', 0, 'name'], 'B'))
    expect(named).toBe(text.replace('name: A', 'name: B'))
    const inline = edit(text.replace('- <<: *base\n    name: A', '- { <<: *base, name: A }'), (d) =>
      d.setIn(['groups', 0, 'name'], 'B'),
    )
    expect(inline).toContain('- { <<: *base, name: B }')
  })
})

/** Makes up a config the way different people write them. */
function make(roll: (n: number) => number): string {
  let n = 0
  const gap = () => ['', '', '', '\n', '\n\n', '   \n'][roll(6)]!
  const behind = () =>
    (roll(3) ? '' : `${' '.repeat(1 + roll(6))}# b${++n}`) +
    // Below a value, further right than what it is in.
    (roll(9) ? '' : `\n${roll(4) ? '' : '\n'}${' '.repeat(12 + roll(3))}# u${++n}`)
  const above = (pad: string) =>
    gap() + (roll(3) ? '' : `${pad}#${roll(4) ? ' ' : ''}c${++n}\n${roll(4) ? '' : gap()}`)
  const values: (() => string)[] = [
    () => `v${++n}`,
    () => `"q: ${++n}"`,
    () => `'#${++n}'`,
    () => `{a: ${++n},  b:   x}`,
    () => `{ a: ${++n} }`,
    () => `[x,   'y${++n}']`,
    () => `[\n          x${++n},   # f${++n}\n          y ]`,
    () => `0${++n}`,
    () => '~',
  ]
  const value = () => values[roll(values.length)]!()
  const space = () => ' '.repeat(1 + (roll(4) ? 0 : roll(4)))

  const mapping = (pad: string, step: number, inList: boolean, depth: number): string =>
    Array.from({ length: 1 + roll(3) }, () => {
      const key = `${above(pad)}${pad}${['k', '"q ', "'s "][roll(6)] ?? 'k'}${++n}`
      const sign = ['|', '|', '|+', '|-'][roll(4)]!
      const quote = /["'](?=[^"']*$)/.exec(key.slice(key.lastIndexOf('\n') + 1))?.[0] ?? ''
      const start = `${key}${quote}:`
      if (depth === 0 || roll(3) === 0) {
        if (roll(8)) return `${start}${space()}${value()}${behind()}\n`
        return `${start} ${sign}${behind()}\n${pad}    # text ${++n}\n\n${pad}    more: ${n}\n`
      }
      const list = roll(2) > 0
      const inner = list && !inList ? pad : pad + ' '.repeat(step)
      const body = list
        ? items(inner, step, depth - 1)
        : mapping(pad + ' '.repeat(step), step, inList, depth - 1)
      return `${start}${behind()}\n${body}`
    }).join('')

  const items = (pad: string, step: number, depth: number): string =>
    Array.from({ length: 1 + roll(4) }, () => {
      const dash = `${above(pad)}${pad}-`
      if (depth === 0 || roll(2)) return `${dash}${space()}${value()}${behind()}\n`
      const inner = ' '.repeat(roll(5) ? 1 : 3)
      const body = mapping(pad + ' ' + inner, step, roll(2) > 0, depth - 1)
      // The first entry is on the line of the dash, without anything above it.
      const first = body.replace(/^(?:[ \t]*(?:#.*)?\n)*/, '')
      return dash + inner + first.trimStart()
    }).join('')

  return (
    Array.from({ length: 1 + roll(4) }, () => {
      const step = [2, 2, 2, 4, 3][roll(5)]!
      const key = `${above('')}s${++n}:`
      switch (roll(4)) {
        case 0:
          return `${key}${space()}${value()}${behind()}\n`
        case 1:
          return `${key}${behind()}\n${items(roll(2) ? '' : ' '.repeat(step), step, 2)}`
        default:
          return `${key}${behind()}\n${mapping(' '.repeat(step), step, roll(2) > 0, 2)}`
      }
    }).join('') +
    (roll(3) ? '' : gap() + `# end ${++n}\n`) +
    gap()
  )
}

/** Everything in a config, each with the way there. */
function inside(doc: Doc): { path: number[]; node: unknown }[] {
  const out: { path: number[]; node: unknown }[] = []
  const walk = (node: unknown, path: number[]) => {
    out.push({ path, node })
    if (isCollection(node))
      node.items.forEach((item, i) => walk(isPair(item) ? item.value : item, [...path, i]))
  }
  walk(doc.contents, [])
  return out
}

const at = (doc: Doc, path: number[]): unknown =>
  path.reduce<unknown>((node, i) => {
    const item: unknown = (node as YAMLSeq).items[i]
    return isPair(item) ? item.value : item
  }, doc.contents)

const commentsOf = (text: string) =>
  (text.match(/(?<=^|\s)#.*$/gm) ?? []).map((c) => c.trim()).sort()

describe('made-up configs', () => {
  it('stay as they are written when nothing is edited', () => {
    let written = 0
    for (let seed = 0; seed < 500; seed++) {
      const text = make(random(seed))
      const plain = rewrite(text, () => {})
      if (plain === null) continue
      written++
      expect(
        edit(text, () => {}),
        `seed ${seed}`,
      ).toBe(text)
    }
    expect(written).toBeGreaterThan(300)
  })

  it('say the same as written anew after an edit', () => {
    let differs = 0
    for (let seed = 0; seed < 1000; seed++) {
      const text = make(random(seed))
      const plain = rewrite(text, change(seed))
      if (plain === null) continue
      const out = edit(text, change(seed))!
      if (out !== plain) differs++
      const why = `seed ${seed} of\n${text}\n== anew\n${plain}\n== kept\n${out}`
      expect(parseDoc(out).errors, why).toEqual([])
      expect(parseDoc(out).toJSON(), why).toEqual(parseDoc(plain).toJSON())
      expect(commentsOf(out), why).toEqual(commentsOf(plain))
    }
    expect(differs).toBeGreaterThan(400)
  })

  // Lines without what puts them in their place: the first entry of an item is behind its dash,
  // and a comment further right than its neighbours may have to come nearer.
  const linesOf = (text: string) =>
    text
      .split('\n')
      .map((line) => line.replace(/^[ -]+/, ''))
      .filter(Boolean)
      .join('\n')

  /** Made-up configs without values that only the library's own way to write them is right for. */
  function* configs(): Generator<[seed: number, text: string]> {
    for (let seed = 0; seed < 1000; seed++) {
      const text = make(random(seed))
      if (!/\[\n|\|\+/.test(text) && rewrite(text, () => {}) !== null) yield [seed, text]
    }
  }

  it('change in one line when one value does', () => {
    let count = 0
    for (const [seed, text] of configs()) {
      const values = inside(parseDoc(text)).filter(({ node }) => {
        if (!isScalar(node) || !node.range) return false
        return !text.slice(node.range[0], node.range[1]).includes('\n')
      })
      if (values.length === 0) continue
      const { path } = values[random(seed + 7)(values.length)]!
      const out = edit(text, (d) => setScalar(at(d, path) as Scalar, 'other'))!
      count++
      expect(out.split('\n').length, `seed ${seed}`).toBe(text.split('\n').length)
      expect(lost(text, out).length, `seed ${seed}`).toBeLessThanOrEqual(1)
    }
    expect(count).toBeGreaterThan(300)
  })

  it.each(['add', 'move', 'remove'])('keep the lines of the others: %s', (how) => {
    let count = 0
    for (const [seed, text] of configs()) {
      const roll = random(seed + 11)
      const all = inside(parseDoc(text)).filter(({ node }) => isCollection(node) && !node.flow)
      if (all.length === 0) continue
      const { path, node } = all[roll(all.length)]!
      const size = (node as YAMLSeq).items.length
      const [i, j] = [roll(size), roll(size)]
      const fn = (d: Doc) => {
        const { items } = at(d, path) as { items: unknown[] }
        if (how === 'remove') items.splice(i, 1)
        else if (how === 'move') move(items, i, j)
        else items.push(isMap(node) ? d.createPair('new', 'value') : new Scalar('value'))
      }
      const [then, now] = [text, edit(text, fn)!].map(linesOf)
      const gone = lost(then!, now!).length
      count++
      if (how !== 'remove') {
        expect(gone, `seed ${seed}`).toBe(0)
        continue
      }
      // No other line is another one now.
      const fewer = then!.split('\n').length - now!.split('\n').length
      // A list without entries is "[]", behind its key or on a line of its own.
      expect(gone, `seed ${seed}`).toBeLessThanOrEqual(size === 1 ? fewer + 2 : fewer)
    }
    expect(count).toBeGreaterThan(300)
  })
})
