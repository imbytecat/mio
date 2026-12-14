import { ArrowDown, ArrowUp, Plus, Search } from 'lucide-react'
import { useState } from 'react'

import { title, type Panel, type Route, type RouteEdit, type State } from '../api.ts'
import { Edit } from '../components/edit.tsx'
import { Notice, Section } from '../components/ui.tsx'

const types = [
  'DOMAIN-SUFFIX',
  'DOMAIN',
  'DOMAIN-KEYWORD',
  'DOMAIN-WILDCARD',
  'DOMAIN-REGEX',
  'GEOSITE',
  'IP-CIDR',
  'IP-CIDR6',
  'GEOIP',
  'IP-ASN',
  'IP-SUFFIX',
  'SRC-IP-CIDR',
  'SRC-IP-ASN',
  'SRC-IP-SUFFIX',
  'SRC-GEOIP',
  'PROCESS-NAME',
  'PROCESS-PATH',
  'PROCESS-NAME-REGEX',
  'PROCESS-PATH-REGEX',
  'PROCESS-NAME-WILDCARD',
  'PROCESS-PATH-WILDCARD',
  'DST-PORT',
  'SRC-PORT',
  'IN-PORT',
  'IN-TYPE',
  'IN-USER',
  'IN-NAME',
  'NETWORK',
  'UID',
  'DSCP',
  'AND',
  'OR',
  'NOT',
]
const examples: Record<string, string> = {
  'IP-CIDR': '192.0.2.0/24',
  'IP-CIDR6': '2001:db8::/32',
  'DOMAIN-SUFFIX': 'example.com',
  DOMAIN: 'login.example.com',
  'DOMAIN-KEYWORD': 'example',
  'DOMAIN-WILDCARD': '*.example.com',
  'DST-PORT': '443',
  GEOIP: 'CN',
  GEOSITE: 'gfw',
  NETWORK: 'udp',
  'PROCESS-NAME': 'app.exe',
  AND: '((DOMAIN,example.com),(NETWORK,UDP))',
}
export function targets(data: State) {
  return data.targets.map((t) => <option key={t}>{t}</option>)
}
export function sections(data: State) {
  return data.sections.length ? (
    data.sections.map((s) => (
      <option key={s.name} value={s.name}>
        {title(s)}
      </option>
    ))
  ) : (
    <option value="main">默认分流</option>
  )
}
export function defaultSection(data: State) {
  return (data.sections.find((s) => !s.beforeOverrides) ?? data.sections[0])?.name ?? 'main'
}

export function RuleEditor({
  panel,
  initial,
  close,
}: {
  panel: Panel
  initial: RouteEdit
  close: () => void
}) {
  const { data } = panel
  const creating = initial.action === 'insert'
  const rule = initial.rule ?? ''
  const [type, pick] = useState(initial.set ? 'RULE-SET' : rule.split(',')[0] || 'DOMAIN-SUFFIX')
  const [value, match] = useState(rule.slice(rule.indexOf(',') + 1))
  const [set, select] = useState(initial.set ?? '')
  const [target, choose] = useState(initial.target ?? 'DIRECT')
  const [section, move] = useState(initial.destination ?? initial.section)
  const [index, place] = useState(initial.position ?? initial.index)
  const layer = data.sections.find((s) => s.name === section)
  const rows = (layer?.routes ?? []).filter(
    (_, i) => creating || section !== initial.section || i !== initial.index,
  )
  const name = (r: Route) => r.rule || data.sets.find((s) => s.name === r.set)?.title || r.set
  const subject =
    initial.rule || data.sets.find((s) => s.name === initial.set)?.title || initial.set
  if (initial.action === 'delete')
    return (
      <Edit
        panel={panel}
        heading="删除分流规则"
        close={close}
        change={() => ({
          route: { action: 'delete', section: initial.section, index: initial.index },
        })}
      >
        <Notice>
          移除「{subject} → {initial.target}」{initial.set ? '，保留规则集。' : '。'}
        </Notice>
      </Edit>
    )
  return (
    <Edit
      panel={panel}
      heading={creating ? '添加规则' : '编辑规则'}
      close={close}
      change={() => ({
        route: {
          action: initial.action,
          section: creating ? section : initial.section,
          index: creating ? index : initial.index,
          ...(creating ? {} : { destination: section, position: index }),
          target,
          ...(type === 'RULE-SET' ? { set } : { rule: `${type},${value.trim()}` }),
        },
      })}
    >
      <div className="segmented">
        <button
          type="button"
          aria-pressed={type !== 'RULE-SET'}
          onClick={() => pick('DOMAIN-SUFFIX')}
        >
          单条规则
        </button>
        <button type="button" aria-pressed={type === 'RULE-SET'} onClick={() => pick('RULE-SET')}>
          引用规则集
        </button>
      </div>
      {type === 'RULE-SET' ? (
        <label className="field">
          规则集
          <select required value={set} onChange={(e) => select(e.target.value)}>
            <option value="">选择规则集</option>
            {data.sets.map((s) => (
              <option key={s.name} value={s.name}>
                {title(s)} · {s.name}
              </option>
            ))}
          </select>
        </label>
      ) : (
        <>
          <label className="field">
            规则类型
            <select aria-label="规则类型" value={type} onChange={(e) => pick(e.target.value)}>
              {types.map((t) => (
                <option key={t}>{t}</option>
              ))}
            </select>
          </label>
          <label className="field">
            匹配内容
            <input
              required
              data-focus
              spellCheck={false}
              value={value}
              placeholder={examples[type] ?? '输入匹配值'}
              onChange={(e) => match(e.target.value)}
            />
          </label>
        </>
      )}
      <label className="field">
        目标出口
        <select value={target} onChange={(e) => choose(e.target.value)}>
          {targets(data)}
        </select>
      </label>
      <div className="columns">
        <label className="field">
          分流层
          <select
            value={section}
            onChange={(e) => {
              move(e.target.value)
              place(0)
            }}
          >
            {sections(data)}
          </select>
        </label>
        <label className="field">
          插入位置
          <select value={index} onChange={(e) => place(Number(e.target.value))}>
            {rows.map((r, i) => (
              <option key={i} value={i}>
                {i + 1} · 在 {name(r)} 之前
              </option>
            ))}
            <option value={rows.length}>{rows.length + 1} · 层末</option>
          </select>
        </label>
      </div>
      <code className="rule-sample">
        {type},{type === 'RULE-SET' ? set : value.trim()},{target}
      </code>
    </Edit>
  )
}

export function Routes({
  panel,
  open,
  editSet,
}: {
  panel: Panel
  open: (r: RouteEdit) => void
  editSet: (name: string) => void
}) {
  const { data } = panel
  const [query, search] = useState('')
  const [fallback, change] = useState<State['fallback']>()
  const q = query.trim().toLowerCase()
  const sets = new Map(data.sets.map((set) => [set.name, set]))
  const available = data.sections.some((s) => !s.beforeOverrides)
  const personal = <div className="order-break">个人规则 · {data.overrides.length}</div>
  let matched = 0
  return (
    <div className="stack">
      <label className="find">
        <Search size={16} />
        <input
          type="search"
          aria-label="查找分流规则"
          value={query}
          onChange={(e) => search(e.target.value)}
          placeholder="搜索规则、规则集或出口"
        />
      </label>
      <div className="table order-table">
        {data.sections.map((sec, n) => {
          const list = sec.routes ?? []
          const rows = list.flatMap((r, i) => {
            const set = r.set ? sets.get(r.set) : undefined
            const label = set ? title(set) : r.rule
            if (
              q &&
              ![label, sec.title, sec.name, r.target, set?.name, set?.rules].some((value) =>
                value?.toLowerCase().includes(q),
              )
            )
              return []
            matched++
            const draft: RouteEdit = { ...r, action: 'replace', section: sec.name, index: i }
            const disabled = set?.format && data.refresh.localRulesOnly
            return [
              <div className="route-record" key={i}>
                <small className="ordinal">{i + 1}</small>
                <div className="route-condition">
                  {set ? (
                    <button className="text" onClick={() => editSet(set.name)}>
                      {label}
                    </button>
                  ) : (
                    <code>{r.rule}</code>
                  )}
                  {set && (
                    <small className="block">RULE-SET · {disabled ? '已停用' : set.name}</small>
                  )}
                </div>
                <span className="route-target">{r.target}</span>
                <div className="actions dense">
                  <button
                    className="icon"
                    aria-label={'上移 ' + label}
                    disabled={i === 0}
                    onClick={() => open({ ...draft, position: i - 1 })}
                  >
                    <ArrowUp size={15} />
                  </button>
                  <button
                    className="icon"
                    aria-label={'下移 ' + label}
                    disabled={i === list.length - 1}
                    onClick={() => open({ ...draft, position: i + 1 })}
                  >
                    <ArrowDown size={15} />
                  </button>
                  <button className="text" onClick={() => open(draft)}>
                    编辑
                  </button>
                  <button className="text bad" onClick={() => open({ ...draft, action: 'delete' })}>
                    删除
                  </button>
                </div>
              </div>,
            ]
          })
          if (q && !rows.length) return null
          return (
            <div key={sec.name}>
              {!q &&
                !sec.beforeOverrides &&
                (n === 0 || data.sections[n - 1]?.beforeOverrides) &&
                personal}
              <div className="layer-title">
                <b>{title(sec)}</b>
                <small>{list.length}</small>
                <button
                  className="text push"
                  onClick={() => open({ action: 'insert', section: sec.name, index: 0 })}
                >
                  <Plus size={14} />
                  添加到此层
                </button>
              </div>
              {rows}
            </div>
          )
        })}
        {!available && !q && personal}
        {q && !matched && <div className="blank">没有匹配的规则</div>}
      </div>
      <Section
        title="兜底规则"
        actions={
          <button className="btn" onClick={() => change(data.fallback)}>
            编辑兜底
          </button>
        }
      >
        <div className="table">
          <div className="row">
            <code className="grow">GEOIP,CN</code>
            <b>{data.fallback.china}</b>
          </div>
          <div className="row">
            <code className="grow">MATCH</code>
            <b>{data.fallback.other}</b>
          </div>
        </div>
      </Section>
      {fallback && (
        <Edit
          heading="编辑兜底"
          panel={panel}
          close={() => change(undefined)}
          change={() => ({ fallback })}
        >
          {(['china', 'other'] as const).map((k) => (
            <label className="field" key={k}>
              {k === 'china' ? '大陆 IP · GEOIP,CN' : '其他流量 · MATCH'}
              <select
                value={fallback[k]}
                onChange={(e) => change({ ...fallback, [k]: e.target.value })}
              >
                {targets(data)}
              </select>
            </label>
          ))}
        </Edit>
      )}
    </div>
  )
}
