import { ArrowDown, ArrowUp, Gauge, Layers, Plus, Search, X } from 'lucide-react'
import { useMemo, useState } from 'react'

import { title, type Panel, type ProxyGroup, type State } from '../api.ts'
import { Edit } from '../components/edit.tsx'
import { Badge, Header, Identity, Notice, Section } from '../components/ui.tsx'

import '../styles/proxy-groups.css'

function routeReferences(data: State) {
  const refs = new Map<string, string[]>()
  function add(target: string, label: string) {
    const entries = refs.get(target)
    if (entries) entries.push(label)
    else refs.set(target, [label])
  }
  const sets = new Map(data.sets.map((set) => [set.name, title(set)]))
  for (const section of data.sections) {
    for (const route of section.routes ?? []) {
      const rule = route.set ? (sets.get(route.set) ?? route.set) : route.rule
      add(route.target, `${title(section)} / ${rule}`)
    }
  }
  for (const rule of data.overrides) add(rule.target, `个人规则 / ${rule.host}`)
  add(data.fallback.china, '兜底 / 大陆 IP')
  add(data.fallback.other, '兜底 / 其他')
  return refs
}

function sourceInfo(data: State, group: ProxyGroup) {
  if (!group.pool && !group.sources) {
    return { label: '', note: '', description: '', sources: [] }
  }
  const pool = group.sources ? undefined : data.pools.find((p) => p.name === group.pool)
  const sources = data.sources.filter((s) =>
    group.sources
      ? group.sources.includes(s.name)
      : pool &&
        (!pool.roles?.length || pool.roles.includes(s.role)) &&
        !pool.except?.includes(s.role),
  )
  const filters = [pool?.country, ...(pool?.keywords ?? [])].filter(Boolean).join('、')
  const names = sources.map(title).join('、')
  return {
    label: pool ? `节点池 ${pool.name}` : '指定来源',
    note: pool?.note,
    description: `${sources.length} 个${filters ? '候选' : ''}来源${names ? ` · ${names}` : ''}${filters ? ` · 节点名匹配 ${filters}` : ''}`,
    sources,
  }
}

function choices(group: ProxyGroup, nodes: string) {
  const order = [...(group.prepend ?? []), ...(nodes ? [nodes] : []), ...(group.append ?? [])]
  return order.join(' → ') || 'DIRECT'
}

function policyChanges(data: State, group: ProxyGroup) {
  const nodes = group.pool || group.sources ? '节点' : ''
  return data.policies.flatMap((policy) => {
    const options = policy.groups?.[group.name]
    if (!options || (options.prepend == null && options.append == null)) return []
    const order = choices(
      {
        ...group,
        prepend: options.prepend ?? group.prepend,
        append: options.append ?? group.append,
      },
      nodes,
    )
    return [`${title(policy)} · ${order}`]
  })
}

function describeGroups(data: State) {
  const refs = routeReferences(data)
  return data.groups.map((group) => {
    const info = sourceInfo(data, group)
    const routes = refs.get(group.name) ?? []
    const policies = policyChanges(data, group)
    const order = choices(group, info.label)
    const mode = group.type === 'select' ? '手动选择' : '自动测速'
    const search = [
      group.name,
      group.note,
      group.type,
      mode,
      order,
      info.description,
      ...info.sources.map((s) => s.name),
      ...routes,
      ...policies,
    ]
      .join(' ')
      .toLowerCase()
    return { group, info, routes, policies, order, mode, search }
  })
}

export function ProxyGroups({ panel }: { panel: Panel }) {
  const { data } = panel
  const [query, search] = useState('')
  const [edit, open] = useState<ProxyGroup | 'new'>()
  const [remove, del] = useState<ProxyGroup>()
  const groups = useMemo(() => describeGroups(data), [data])
  const term = query.trim().toLowerCase()
  const items = term ? groups.filter((item) => item.search.includes(term)) : groups
  return (
    <>
      <Header title="代理组">
        <button className="primary" onClick={() => open('new')}>
          <Plus size={16} />
          创建代理组
        </button>
      </Header>
      <label className="find">
        <Search size={16} />
        <input
          type="search"
          aria-label="搜索代理组"
          placeholder="搜索代理组、来源、成员或分流规则"
          value={query}
          onChange={(e) => search(e.target.value)}
        />
      </label>
      <Section title={term ? '搜索结果' : '全部代理组'} count={items.length}>
        <div className="table">
          {!items.length && <div className="blank">{term ? '没有匹配的代理组' : '暂无代理组'}</div>}
          {items.map(({ group, info, routes, policies, order, mode }) => (
            <div className="resource proxy-group" key={group.name}>
              <Identity
                icon={group.type === 'select' ? Layers : Gauge}
                title={group.name}
                tone={group.type === 'select' ? '' : 'blue'}
                detail={
                  group.type === 'url-test' && group.tolerance != null
                    ? `${mode} · 容差 ${group.tolerance} ms`
                    : mode
                }
              />
              <div className="proxy-summary">
                <div>{order}</div>
                <small>{info.description || '仅固定成员'}</small>
                <div className="actions">
                  {routes.length ? (
                    <details>
                      <summary>{routes.length} 条分流引用</summary>
                      {routes.map((route, index) => (
                        <small className="block" key={index}>
                          {route}
                        </small>
                      ))}
                    </details>
                  ) : (
                    <small>暂无分流引用</small>
                  )}
                  {policies.length > 0 && <Badge warn>策略覆盖</Badge>}
                </div>
                {policies.map((policy) => (
                  <small className="warn" key={policy}>
                    {policy}
                  </small>
                ))}
              </div>
              <div className="actions dense">
                <button className="text" onClick={() => open(group)}>
                  编辑
                </button>
                <button className="text bad" onClick={() => del(group)}>
                  删除
                </button>
              </div>
            </div>
          ))}
        </div>
      </Section>
      {edit && <GroupEditor panel={panel} initial={edit} close={() => open(undefined)} />}
      {remove && (
        <Edit
          panel={panel}
          heading="删除代理组"
          close={() => del(undefined)}
          change={() => ({ proxyGroup: { action: 'delete', name: remove.name } })}
        >
          <Notice>将删除代理组「{remove.name}」。节点来源保留。</Notice>
          <p>{choices(remove, sourceInfo(data, remove).label)}</p>
        </Edit>
      )}
    </>
  )
}

function GroupEditor({
  panel,
  initial,
  close,
}: {
  panel: Panel
  initial: ProxyGroup | 'new'
  close: () => void
}) {
  const { data } = panel
  const creating = initial === 'new'
  const [draft, set] = useState<ProxyGroup>(() =>
    creating
      ? {
          name: '',
          type: 'select',
          tolerance: null,
          note: '',
          pool: data.pools[0]?.name ?? '',
          prepend: null,
          append: null,
        }
      : initial,
  )
  const [mode, choose] = useState<'pool' | 'sources' | 'fixed'>(
    draft.sources || (creating && !draft.pool && data.sources.length)
      ? 'sources'
      : draft.pool
        ? 'pool'
        : 'fixed',
  )
  const [selected, select] = useState(draft.sources ?? [])
  const group = { ...draft, name: draft.name.trim() }
  if (mode === 'sources') {
    group.sources = selected
    group.pool = !creating && initial.sources ? initial.pool : ''
  } else {
    delete group.sources
    group.pool = mode === 'pool' ? draft.pool || data.pools[0]?.name || '' : ''
  }
  const info = sourceInfo(data, group)
  const policies = creating ? [] : policyChanges(data, { ...group, name: initial.name })
  return (
    <Edit
      panel={panel}
      heading={creating ? '创建代理组' : '编辑代理组'}
      close={close}
      wide
      change={() => {
        if (!group.name) throw new Error('请填写代理组名称')
        if (mode === 'sources' && !selected.length) throw new Error('请至少选择一个节点来源')
        if (mode === 'fixed' && !group.prepend?.length && !group.append?.length) {
          throw new Error('请至少添加一个固定成员')
        }
        return {
          proxyGroup: creating
            ? { action: 'create', group }
            : { action: 'update', name: initial.name, group },
        }
      }}
    >
      <div className="columns">
        <label className="field">
          代理组名称
          <input
            data-focus
            required
            value={draft.name}
            onChange={(e) => set({ ...draft, name: e.target.value })}
          />
        </label>
        <div className="flex">
          <label className="field grow">
            类型
            <select
              value={draft.type}
              onChange={(e) =>
                set({ ...draft, type: e.target.value === 'select' ? 'select' : 'url-test' })
              }
            >
              <option value="select">手动选择 · select</option>
              <option value="url-test">自动测速 · url-test</option>
            </select>
          </label>
          {draft.type === 'url-test' && (
            <label className="field proxy-tolerance">
              容差（ms）
              <input
                type="number"
                min={0}
                max={10000}
                placeholder="默认"
                value={draft.tolerance ?? ''}
                onChange={(e) =>
                  set({ ...draft, tolerance: e.target.value ? e.target.valueAsNumber : null })
                }
              />
            </label>
          )}
        </div>
      </div>
      <div className="field">
        <div className="split wrap">
          <h3>节点来源</h3>
          <div className="segmented">
            <button
              type="button"
              aria-pressed={mode === 'pool'}
              disabled={!data.pools.length}
              onClick={() => choose('pool')}
            >
              节点池
            </button>
            <button
              type="button"
              aria-pressed={mode === 'sources'}
              onClick={() => choose('sources')}
            >
              指定来源
            </button>
            <button type="button" aria-pressed={mode === 'fixed'} onClick={() => choose('fixed')}>
              仅固定成员
            </button>
          </div>
        </div>
        {mode === 'sources' && (
          <div className="choices node-table">
            {!data.sources.length && <div className="blank">请先添加节点来源</div>}
            {data.sources.map((source) => (
              <label key={source.name} className="choice">
                <input
                  type="checkbox"
                  value={source.name}
                  checked={selected.includes(source.name)}
                  onChange={(e) =>
                    select(
                      e.target.checked
                        ? [...selected, source.name]
                        : selected.filter((name) => name !== source.name),
                    )
                  }
                />
                <span>
                  {title(source)}
                  {source.title && source.title !== source.name && <small> · {source.name}</small>}
                </span>
                <small className="push">{source.count} 个节点</small>
              </label>
            ))}
          </div>
        )}
        {mode === 'pool' && (
          <>
            <select
              aria-label="节点池"
              required
              value={group.pool}
              onChange={(e) => set({ ...draft, pool: e.target.value })}
            >
              {data.pools.map((pool) => (
                <option key={pool.name} value={pool.name}>
                  {pool.name}
                </option>
              ))}
            </select>
            {info.note && <small>{info.note}</small>}
          </>
        )}
        {mode !== 'fixed' && (
          <>
            <small>{info.description}</small>
            <small>只使用订阅包含的节点，按订阅中的顺序排列。</small>
          </>
        )}
      </div>
      <div className="field">
        <h3>成员顺序</h3>
        {policies.length > 0 && (
          <Notice>
            以下策略会覆盖固定成员
            {policies.map((policy) => (
              <div key={policy}>{policy}</div>
            ))}
          </Notice>
        )}
        <MemberOrder
          group={group}
          nodes={info.label}
          targets={data.targets.filter((name) => creating || name !== initial.name)}
          update={(prepend, append) => set({ ...draft, prepend, append })}
        />
      </div>
      <label className="field">
        备注
        <textarea
          rows={2}
          value={draft.note}
          onChange={(e) => set({ ...draft, note: e.target.value })}
        />
      </label>
    </Edit>
  )
}

function MemberOrder({
  group,
  nodes,
  targets,
  update,
}: {
  group: ProxyGroup
  nodes: string
  targets: string[]
  update: (prepend: string[], append: string[]) => void
}) {
  // Keep the dynamic block in the same list so arrows can move an option across it.
  const before = group.prepend ?? []
  const after = group.append ?? []
  const members = [...before, ...(nodes ? [null] : []), ...after]
  const available = targets.filter((name) => !members.includes(name))
  function change(next: (string | null)[], removed?: number) {
    const boundary = next.indexOf(null)
    if (boundary !== -1) next.splice(boundary, 1)
    // In fixed-only mode policies can still override either side independently.
    const split = nodes
      ? boundary
      : before.length - (removed !== undefined && removed < before.length ? 1 : 0)
    const fixed = next as string[]
    update(fixed.slice(0, split), fixed.slice(split))
  }
  function add(prepend: boolean) {
    const label = !nodes ? '添加代理组或内置出口' : prepend ? '添加到节点前' : '添加到节点后'
    return (
      <select
        aria-label={label}
        value=""
        disabled={!available.length}
        onChange={(e) => {
          if (prepend || (!nodes && !after.length)) update([...before, e.target.value], after)
          else update(before, [...after, e.target.value])
        }}
      >
        <option disabled value="">
          {label}
        </option>
        {available.map((name) => (
          <option key={name} value={name}>
            {name}
          </option>
        ))}
      </select>
    )
  }
  return (
    <>
      <div className="table proxy-members">
        {!members.length && <div className="blank">请添加固定成员</div>}
        {members.map((name, index) => {
          const label = name ?? nodes
          function move(to: number) {
            const next = members.toSpliced(index, 1)
            next.splice(to, 0, name)
            change(next)
          }
          return (
            <div key={index} className="row">
              <span className="grow">{label}</span>
              {index === 0 ? (
                <Badge>{group.type === 'select' ? '首选' : '首项'}</Badge>
              ) : (
                <button
                  type="button"
                  className="text"
                  aria-label={`置顶 ${label}`}
                  onClick={() => move(0)}
                >
                  置顶
                </button>
              )}
              <div className="actions dense">
                <button
                  type="button"
                  className="icon"
                  aria-label={`上移 ${label}`}
                  disabled={!index}
                  onClick={() => move(index - 1)}
                >
                  <ArrowUp size={16} />
                </button>
                <button
                  type="button"
                  className="icon"
                  aria-label={`下移 ${label}`}
                  disabled={index === members.length - 1}
                  onClick={() => move(index + 1)}
                >
                  <ArrowDown size={16} />
                </button>
                <button
                  type="button"
                  className="icon bad"
                  aria-label={`移除 ${label}`}
                  disabled={name === null}
                  onClick={() => change(members.toSpliced(index, 1), index)}
                >
                  <X size={16} />
                </button>
              </div>
            </div>
          )
        })}
      </div>
      <div className="flex">
        {nodes && add(true)}
        {add(false)}
      </div>
      <small>
        {group.type === 'select' ? '默认选择首个成员' : '按延迟自动选择'}
        {nodes &&
          !before.length &&
          `，无节点时${group.type === 'select' ? `首选 ${after[0] ?? 'DIRECT'}` : after.length ? '只测固定成员' : '使用 DIRECT'}`}
        。
      </small>
    </>
  )
}
