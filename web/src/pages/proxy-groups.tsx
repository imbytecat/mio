import {
  ArrowDownOutlined,
  ArrowUpOutlined,
  CloseOutlined,
  DashboardOutlined,
  GroupOutlined,
  PlusOutlined,
  SearchOutlined,
} from '@ant-design/icons'
import { arrayMove } from '@dnd-kit/sortable'
import {
  Button,
  Card,
  Checkbox,
  Collapse,
  Empty,
  Input,
  Pagination,
  Segmented,
  Select,
  Tag,
} from 'antd'
import { useMemo, useState } from 'react'

import { title, type Panel, type ProxyGroup, type State } from '../api.ts'
import { Edit } from '../components/edit.tsx'
import { SortableList } from '../components/sortable-list.tsx'
import { Header, Identity, Notice, Section } from '../components/ui.tsx'
import { displayNames, destination } from '../labels.ts'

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

function poolName(data: State, pool: State['pools'][number]) {
  if (pool.country)
    return (
      new Intl.DisplayNames('zh-CN', { type: 'region' }).of(pool.country.toUpperCase()) ?? pool.name
    )
  const matches = data.roles.filter(
    (r) => (!pool.roles?.length || pool.roles.includes(r.name)) && !pool.except?.includes(r.name),
  )
  const scope = matches.length === data.roles.length ? '全部节点' : matches.map(title).join('、')
  return pool.keywords?.length ? `${scope} · ${pool.keywords.join('、')}` : scope || pool.name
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
    label: pool ? poolName(data, pool) : '所选来源的节点',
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

const pageSize = 12

export function ProxyGroups({ panel }: { panel: Panel }) {
  const { data } = panel
  const [query, search] = useState('')
  const [type, filter] = useState<ProxyGroup['type'] | 'all'>('all')
  const [page, setPage] = useState(1)
  const [edit, open] = useState<ProxyGroup | 'new'>()
  const [remove, del] = useState<ProxyGroup>()
  const groups = useMemo(() => describeGroups(data), [data])
  const term = query.trim().toLowerCase()
  const filtered = !!term || type !== 'all'
  const items = filtered
    ? groups.filter(
        (item) => (type === 'all' || item.group.type === type) && item.search.includes(term),
      )
    : groups
  const current = Math.min(page, Math.ceil(items.length / pageSize) || 1)
  return (
    <>
      <Header title="代理组">
        <Button type="primary" icon={<PlusOutlined />} onClick={() => open('new')}>
          创建代理组
        </Button>
      </Header>
      <div className="proxy-filters">
        <Input
          allowClear
          prefix={<SearchOutlined />}
          aria-label="搜索代理组"
          placeholder="搜索代理组、来源、成员或分流规则"
          value={query}
          onChange={(e) => {
            search(e.target.value)
            setPage(1)
          }}
        />
        <Segmented<typeof type>
          block
          aria-label="筛选代理组类型"
          value={type}
          options={[
            { label: '全部', value: 'all' },
            { label: '手动选择', value: 'select' },
            { label: '自动测速', value: 'url-test' },
          ]}
          onChange={(value) => {
            filter(value)
            setPage(1)
          }}
        />
      </div>
      <Section title={filtered ? '筛选结果' : '全部代理组'} count={items.length}>
        <Card size="small" className="proxy-list">
          {!items.length && (
            <Empty
              image={Empty.PRESENTED_IMAGE_SIMPLE}
              description={filtered ? '没有匹配的代理组' : '暂无代理组'}
            />
          )}
          {items
            .slice((current - 1) * pageSize, current * pageSize)
            .map(({ group, info, routes, policies, order, mode }) => (
              <article className="proxy-group" key={group.name}>
                <Identity
                  icon={group.type === 'select' ? GroupOutlined : DashboardOutlined}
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
                  {!group.note && !info.description && !policies.length && !routes.length ? (
                    <small>仅固定成员 · 暂无分流引用</small>
                  ) : (
                    <Collapse
                      ghost
                      size="small"
                      items={[
                        {
                          key: 'details',
                          label: (
                            <div className="proxy-meta">
                              <span>
                                {info.label ? `${info.sources.length} 个来源` : '仅固定成员'}
                              </span>
                              <span>
                                {routes.length ? `${routes.length} 条分流引用` : '暂无分流引用'}
                              </span>
                              {policies.length > 0 && <Tag color="gold">策略覆盖</Tag>}
                            </div>
                          ),
                          children: (
                            <div className="proxy-details">
                              {group.note && <div>{group.note}</div>}
                              {info.description && <div>{info.description}</div>}
                              {policies.map((policy) => (
                                <div className="warn" key={policy}>
                                  {policy}
                                </div>
                              ))}
                              {routes.map((route, index) => (
                                <div key={index}>{route}</div>
                              ))}
                            </div>
                          ),
                        },
                      ]}
                    />
                  )}
                </div>
                <div className="proxy-actions">
                  <Button
                    type="link"
                    size="small"
                    aria-label={`编辑 ${group.name}`}
                    onClick={() => open(group)}
                  >
                    编辑
                  </Button>
                  <Button
                    type="text"
                    danger
                    size="small"
                    aria-label={`删除 ${group.name}`}
                    onClick={() => del(group)}
                  >
                    删除
                  </Button>
                </div>
              </article>
            ))}
        </Card>
        <Pagination
          align="end"
          size="small"
          hideOnSinglePage
          showLessItems
          showSizeChanger={false}
          total={items.length}
          pageSize={pageSize}
          current={current}
          onChange={setPage}
        />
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
          <p className="break">{choices(remove, sourceInfo(data, remove).label)}</p>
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
    draft.sources || (creating && data.sources.length) ? 'sources' : draft.pool ? 'pool' : 'fixed',
  )
  const [selected, select] = useState(draft.sources ?? [])
  const sourceNames = displayNames(data.sources)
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
          <Input
            data-focus
            required
            value={draft.name}
            onChange={(e) => set({ ...draft, name: e.target.value })}
          />
        </label>
        <div className="flex">
          <div className="field grow">
            类型
            <Select<ProxyGroup['type']>
              aria-label="类型"
              value={draft.type}
              onChange={(type) => set({ ...draft, type })}
              options={[
                { value: 'select', label: '手动选择' },
                { value: 'url-test', label: '自动测速' },
              ]}
            />
          </div>
          {draft.type === 'url-test' && (
            <label className="field proxy-tolerance">
              容差（ms）
              <Input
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
          <Segmented<typeof mode>
            aria-label="节点来源"
            value={mode}
            onChange={choose}
            options={[
              { label: '选来源', value: 'sources' },
              { label: '自动筛选', value: 'pool', disabled: !data.pools.length },
              { label: '仅固定项', value: 'fixed' },
            ]}
          />
        </div>
        {mode === 'sources' && (
          <div className="proxy-sources">
            {!data.sources.length && <div className="blank">请先添加节点来源</div>}
            {data.sources.map((source) => (
              <Checkbox
                key={source.name}
                checked={selected.includes(source.name)}
                onChange={(e) =>
                  select(
                    e.target.checked
                      ? [...selected, source.name]
                      : selected.filter((name) => name !== source.name),
                  )
                }
              >
                {sourceNames.get(source.name)}
                <small> · {source.count} 个节点</small>
              </Checkbox>
            ))}
          </div>
        )}
        {mode === 'pool' && (
          <>
            <Select
              aria-label="自动筛选"
              showSearch={{ optionFilterProp: 'label' }}
              value={group.pool}
              onChange={(pool) => set({ ...draft, pool })}
              options={data.pools.map((pool) => ({
                value: pool.name,
                label: poolName(data, pool),
              }))}
            />
          </>
        )}
        {mode === 'pool' && <small>{info.description}</small>}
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
        <Input.TextArea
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
  const options = available.map((name) => ({ value: name, label: destination(name) }))
  return (
    <>
      <div className="table proxy-members">
        {!members.length && <div className="blank">请添加固定成员</div>}
        <SortableList
          label="代理组成员顺序"
          move={(from, to) => change(arrayMove(members, from, to))}
          rows={members.map((name, index) => {
            const label = name === null ? nodes : destination(name)
            function move(to: number) {
              change(arrayMove(members, index, to))
            }
            return {
              id: `member-${index}`,
              label,
              content: (
                <div className="row grow">
                  <span className={name === null ? 'grow break proxy-dynamic' : 'grow break'}>
                    {label}
                  </span>
                  {index === 0 ? (
                    <Tag color="blue">{group.type === 'select' ? '首选' : '首项'}</Tag>
                  ) : (
                    <Button
                      type="link"
                      size="small"
                      aria-label={`置顶 ${label}`}
                      onClick={() => move(0)}
                    >
                      置顶
                    </Button>
                  )}
                  <div className="proxy-actions">
                    <Button
                      type="text"
                      icon={<ArrowUpOutlined />}
                      aria-label={`上移 ${label}`}
                      disabled={!index}
                      onClick={() => move(index - 1)}
                    />
                    <Button
                      type="text"
                      icon={<ArrowDownOutlined />}
                      aria-label={`下移 ${label}`}
                      disabled={index === members.length - 1}
                      onClick={() => move(index + 1)}
                    />
                    <Button
                      type="text"
                      danger
                      icon={<CloseOutlined />}
                      aria-label={`移除 ${label}`}
                      disabled={name === null}
                      onClick={() => change(members.toSpliced(index, 1), index)}
                    />
                  </div>
                </div>
              ),
            }
          })}
        />
      </div>
      <Select<string>
        aria-label="添加成员"
        placeholder="添加代理组、直连或其他出口"
        showSearch={{ optionFilterProp: 'label' }}
        value={null}
        disabled={!available.length}
        options={options}
        onChange={(name) =>
          nodes || after.length
            ? update(before, [...after, name])
            : update([...before, name], after)
        }
      />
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
