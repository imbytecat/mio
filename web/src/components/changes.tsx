import { useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'
import { isMap, isSeq, isPair, isScalar } from 'yaml'

import { providersOf } from '@/components/library/model'
import { isOff } from '@/lib/config'
import { queries } from '@/lib/query'
import { allRules, groupsOf, readRules, ruleCategory, splitRule } from '@/lib/rules'
import { librarySets, setsByName } from '@/lib/rulesets'
import type { RuleSet } from '@/lib/types'
import { beginning, firstFew, quotedFew } from '@/lib/utils'
import { parseDoc } from '@/lib/yaml/doc'
import { str } from '@/lib/yaml/values'

/** Stands for the groups of `rules`, whose rules are told by themselves. */
const RULE_GROUPS = 'rules/groups'
/** Stands for all that is no list. */
const SETTINGS = '*'

/** The parts of a config, and what the things in each are counted in. */
const parts: Record<string, [label: string, unit: string]> = {
  'proxy-providers': ['节点来源', '个'],
  proxies: ['节点', '个'],
  'proxy-groups': ['策略组', '个'],
  rules: ['分流规则', '条'],
  [RULE_GROUPS]: ['规则分组', '个'],
  'rule-providers': ['规则集', '个'],
  'sub-rules': ['子规则', '组'],
  [SETTINGS]: ['设置', '项'],
}

/** Settings that go by another name than their key. */
const settings: Record<string, string> = {
  dns: 'DNS',
  tun: 'TUN',
  sniffer: '域名嗅探',
  hosts: 'Hosts',
}

interface Item {
  /** What makes it the same thing after a change. */
  id: string
  name: string
  /** All there is to it, but for whether it is switched off. */
  signature: string
  off: boolean
  /** What it is besides its name, which makes it the same thing under another one. */
  rest?: string
}

/** The same for things that nothing was done to. */
const whole = ({ signature, off }: Item) => `${off ? '-' : ''}${signature}`

const short = (text: string) => {
  const start = beginning(text, 40)
  return start === text ? text : `${start}…`
}

/** What a rule matches, with its type where that takes more than a look, and where it leads. */
function ruleName(raw: string, sets: Map<string, RuleSet>): string {
  const { type, payload, outbound } = splitRule(raw)
  const plain = ['domain', 'ip', 'set'].includes(ruleCategory(type) ?? '')
  const value = short((type === 'RULE-SET' && sets.get(payload)?.name) || payload)
  const what = [plain ? '' : type, value].filter(Boolean).join(' ')
  return outbound ? `${what} → ${outbound}` : what
}

const signatureOf = (value: unknown) =>
  isScalar(value) ? JSON.stringify(value.value) : String(value)

/** What is in a config. Null when it has syntax errors, as that is anyone's guess then. */
function snapshot(text: string, library: RuleSet[] | undefined) {
  const doc = parseDoc(text)
  if (doc.errors.length > 0) return null
  const sets = setsByName(doc, library)
  const items = new Map<string, Item[]>()
  let layout = ''
  if (!isMap(doc.contents)) return { items, layout }
  const others: Item[] = []
  for (const { key: node, value } of doc.contents.items) {
    const key = str(node)
    if (key === 'rules' && isSeq(value)) {
      const entries = readRules(value)
      items.set(
        key,
        allRules(entries).map(({ raw, note, disabled }) => {
          const { type, payload } = splitRule(raw)
          return {
            id: `${type},${payload}`,
            name: ruleName(raw, sets),
            signature: JSON.stringify([raw, note]),
            off: disabled,
          }
        }),
      )
      items.set(
        RULE_GROUPS,
        groupsOf(entries).map(({ name, note, disabled }) => ({
          id: name,
          name,
          signature: JSON.stringify([name, note]),
          off: disabled,
        })),
      )
      layout = entries.map((e) => (e.kind === 'group' ? e.rules.length : '-')).join()
    } else if (Object.hasOwn(parts, key)) {
      const list = isSeq(value) || isMap(value) ? value.items : []
      items.set(
        key,
        list.map((x) => {
          const [thing, id] = isPair(x)
            ? [x.value, str(x.key)]
            : [x, isMap(x) ? str(x.get('name')) : '']
          const name = short((key === 'rule-providers' && sets.get(id)?.name) || id)
          const rest = isMap(thing)
            ? JSON.stringify({
                ...thing.toJSON(),
                disabled: undefined,
                ...(thing === x && { name: '' }),
              })
            : signatureOf(thing)
          const off = isMap(thing) && isOff(thing)
          return { id, name, signature: JSON.stringify([id, rest]), off, rest }
        }),
      )
    } else {
      const name = Object.hasOwn(settings, key) ? settings[key]! : key
      const signature = JSON.stringify([key, signatureOf(value)])
      others.push({ id: key, name, signature, off: false })
    }
  }
  // Settings are the same in any order.
  others.sort((a, b) => (a.id < b.id ? -1 : 1))
  items.set(SETTINGS, others)
  return { items, layout }
}

/** What was done to the things in a list, besides moving them, and the names of these. */
function compare(before: Item[], after: Item[]): [how: string, names: string[]][] {
  const kept = Map.groupBy(before, whole)
  const fresh = after.filter((item) => !kept.get(whole(item))?.shift())
  const gone = Map.groupBy([...kept.values()].flat(), (item) => item.id)
  const added: Item[] = []
  const changed: { was: Item; now: Item }[] = []
  for (const now of fresh) {
    const was = now.id ? gone.get(now.id)?.shift() : undefined
    if (was) changed.push({ was, now })
    else added.push(now)
  }
  const removed = [...gone.values()].flat()
  const renamed = removed.flatMap((was) => {
    const at = added.findIndex((item) => item.rest !== undefined && item.rest === was.rest)
    return at < 0 ? [] : [{ was, now: added.splice(at, 1)[0]! }]
  })
  const edited = changed.filter(({ was, now }) => was.signature !== now.signature)
  const switched = (off: boolean) =>
    [...changed, ...renamed].filter(({ was, now }) => was.off !== off && now.off === off)
  const namesOf = (items: Item[]) => items.map(({ name }) => name || '未命名')
  const nowOf = (items: { now: Item }[]) => namesOf(items.map(({ now }) => now))
  return [
    ['新增', namesOf(added)],
    ['修改', nowOf(edited)],
    ['重命名', renamed.map(({ was, now }) => namesOf([was, now]).join(' → '))],
    ['启用', nowOf(switched(false))],
    ['停用', nowOf(switched(true))],
    ['移除', namesOf(removed.filter((item) => !renamed.some(({ was }) => was === item)))],
  ]
}

interface Change {
  /** The part of the config. */
  part: string
  /** What was done, and the names of what it was done to. */
  done: [how: string, what: string][]
}

export function changes(before: string, after: string, library?: RuleSet[]): Change[] {
  if (before === after) return []
  const a = snapshot(before, library)
  const b = snapshot(after, library)
  if (!a || !b) return []
  const listsOf = (key: string) => [a.items.get(key) ?? [], b.items.get(key) ?? []] as const
  const same = (key: string) => {
    const [prev, next] = listsOf(key)
    return prev.length === next.length && prev.every((v, i) => whole(v) === whole(next[i]!))
  }
  const out: Change[] = []
  for (const [key, [part, unit]] of Object.entries(parts)) {
    if (same(key)) {
      // Rules that only went into or out of a group are the same, in the same order.
      if (key === 'rules' && same(RULE_GROUPS) && a.layout !== b.layout)
        out.push({ part, done: [['调整分组', '']] })
      continue
    }
    const done = compare(...listsOf(key))
      .filter(([, names]) => names.length > 0)
      .map(([how, names]): [string, string] => [how, firstFew(names, unit)])
    out.push({ part, done: done.length > 0 ? done : [['调整顺序', '']] })
  }
  return out.length > 0 ? out : [{ part: '格式或注释', done: [['修改', '']] }]
}

/** What is different, in the words of the panel. */
export function Changes({ before, after }: { before: string; after: string }) {
  const library = useQuery(queries.ruleSets).data
  const items = useMemo(() => changes(before, after, library), [before, after, library])
  if (items.length === 0) return null
  return (
    <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-[13px] leading-relaxed">
      {items.map(({ part, done }) => (
        <div key={part} className="contents">
          <dt className="text-muted-foreground">{part}</dt>
          <dd className="grid gap-0.5">
            {done.map(([how, what]) => (
              <p key={how} className="wrap-anywhere">
                <span className={what && 'mr-0.5 text-muted-foreground'}>{how}</span> {what}
              </p>
            ))}
          </dd>
        </div>
      ))}
    </dl>
  )
}

/** What someone changed in the library since a version, which going back to it leaves as it is. */
export function EditedSince({ text, at }: { text: string; at: number }) {
  const sources = useQuery(queries.sources)
  const sets = useQuery(queries.ruleSets)
  const ids = useMemo(() => {
    const doc = parseDoc(text)
    return {
      sources: new Set(providersOf(doc).map((p) => p.id)),
      sets: new Set(librarySets(doc).values()),
    }
  }, [text])
  const edited = [
    ...(sources.data ?? []).filter((s) => ids.sources.has(s.id)),
    ...(sets.data ?? []).filter((s) => ids.sets.has(s.id)),
  ].filter((s) => s.updated > at)
  if (edited.length === 0) return null
  return (
    <p className="text-xs text-muted-foreground">
      {quotedFew(
        edited.map((s) => s.name),
        '项',
      )}
      在此之后修改过，不会一起恢复
    </p>
  )
}
