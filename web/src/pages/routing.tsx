import { BookmarkPlus, ChevronRight, Clock, Globe, Plus, Search, X } from 'lucide-react'
import { useState } from 'react'

import { api, type Panel, type RouteEdit, type RuleDetails, type Override } from '../api.ts'
import { Edit } from '../components/edit.tsx'
import {
  Badge,
  Dialog,
  Header,
  Identity,
  Notice,
  Section,
  timestamp,
  useAction,
} from '../components/ui.tsx'
import { Destination } from '../routing/destination.tsx'
import { normalizeHost, readHosts } from '../routing/inbox-hosts.ts'
import { Routes, RuleEditor, targets, defaultSection } from '../routing/routes.tsx'
import { RuleSetEditor } from '../routing/rule-set-editor.tsx'
import { Template } from '../routing/template.tsx'

export function Routing({
  panel,
  initial = '',
  quick = false,
}: {
  panel: Panel
  initial?: string
  quick?: boolean
}) {
  const { data } = panel
  const [route, edit] = useState<RouteEdit>()
  const [set, pick] = useState<RuleDetails | 'new'>()
  const [remove, del] = useState<{ name: string; route?: RouteEdit }>()
  const [tool, show] = useState<'query' | 'template'>()
  const action = useAction()
  const editSet = (name: string) =>
    void action.run(async () => pick(await api<RuleDetails>('rules/' + name)))
  const insert = (set?: string) =>
    edit({ action: 'insert', index: 0, section: defaultSection(data), ...(set ? { set } : {}) })
  if (quick) return <Query panel={panel} initial={initial} />
  return (
    <>
      <Header title="分流规则">
        <div className="actions">
          <button className="btn" onClick={() => show('query')}>
            <Search size={15} />
            查域名
          </button>
          <button className="btn" onClick={() => show('template')}>
            分流模板
          </button>
          <button className="btn" onClick={() => pick('new')}>
            <Plus size={15} />
            添加规则集
          </button>
          <button className="primary" onClick={() => insert()}>
            <Plus size={15} />
            添加规则
          </button>
        </div>
      </Header>
      {action.failure}
      <Routes
        panel={panel}
        open={edit}
        editSet={editSet}
        removeSet={del}
        personal={(q) => <Personal query={q} panel={panel} />}
      />
      {tool && (
        <Dialog
          title={tool === 'query' ? '查询分流' : '分流模板'}
          close={() => show(undefined)}
          wide
        >
          {tool === 'query' ? (
            <Query panel={panel} initial={initial} />
          ) : (
            <Template panel={panel} />
          )}
        </Dialog>
      )}
      {route && <RuleEditor panel={panel} initial={route} close={() => edit(undefined)} />}
      {set && (
        <RuleSetEditor
          panel={panel}
          {...(set === 'new' ? {} : { current: set })}
          close={() => pick(undefined)}
        />
      )}
      {remove && (
        <RuleSetEditor
          panel={panel}
          remove={remove.name}
          reference={remove.route}
          close={() => del(undefined)}
        />
      )}
    </>
  )
}

function Personal({ panel, query }: { panel: Panel; query: string }) {
  const { data } = panel
  const [draft, set] = useState<Override>()
  const [removing, del] = useState<Override>()
  const [previous, lock] = useState(false)
  const rows = data.overrides.filter(
    (o) => !query || [o.host, o.target].some((value) => value.toLowerCase().includes(query)),
  )
  if (query && !rows.length) return null
  return (
    <div className="personal-band">
      <div className="order-break">
        <b>个人规则</b>
        <small>{rows.length}</small>
        <button
          className="text push"
          onClick={() => {
            lock(false)
            set({ host: '', target: 'DIRECT', expiresAt: 0, includeSubdomains: false })
          }}
        >
          添加个人规则
        </button>
      </div>
      <div>
        {rows.map((o) => (
          <div className="row wrap" key={o.host}>
            <Identity
              icon={o.expiresAt ? Clock : Globe}
              title={
                <>
                  {o.host} <small className="origin">个人</small>
                </>
              }
              detail={
                (o.includeSubdomains ? '含子域名' : '仅此域名') +
                (o.expiresAt ? ' · ' + timestamp(o.expiresAt) + ' 到期' : '')
              }
            />
            {o.expiresAt > 0 && o.expiresAt * 1000 <= Date.now() && <Badge warn>已到期</Badge>}
            <b>{o.target}</b>
            <div className="actions dense">
              <button
                className="text"
                onClick={() => {
                  lock(true)
                  set(o)
                }}
              >
                编辑
              </button>
              <button className="text bad" onClick={() => del(o)}>
                删除
              </button>
            </div>
          </div>
        ))}
      </div>
      {draft && (
        <Edit
          panel={panel}
          heading={previous ? '编辑个人规则' : '添加个人规则'}
          close={() => set(undefined)}
          change={() => {
            const host = normalizeHost(draft.host)
            if (!host) throw new Error('请填写有效域名')
            if (!previous && data.overrides.some((o) => o.host === host))
              throw new Error('已有同域名规则，请直接编辑')
            return { override: { ...draft, host } }
          }}
        >
          <label className="field">
            域名
            <input
              data-focus
              required
              readOnly={previous}
              value={draft.host}
              placeholder="example.com"
              onChange={(e) => set({ ...draft, host: e.target.value })}
            />
          </label>
          <label className="field">
            目标出口
            <select
              value={draft.target}
              onChange={(e) => set({ ...draft, target: e.target.value })}
            >
              {targets(data)}
            </select>
          </label>
          <label className="flex">
            <input
              type="checkbox"
              checked={draft.includeSubdomains}
              onChange={(e) => set({ ...draft, includeSubdomains: e.target.checked })}
            />
            包括子域名
          </label>
          <label className="flex">
            <input
              type="checkbox"
              checked={!!draft.expiresAt}
              onChange={(e) =>
                set({
                  ...draft,
                  expiresAt: e.target.checked ? Math.floor(Date.now() / 1000) + 1800 : 0,
                })
              }
            />
            {draft.expiresAt ? timestamp(draft.expiresAt) + ' 到期' : '30 分钟后到期'}
          </label>
        </Edit>
      )}
      {removing && (
        <Edit
          panel={panel}
          heading="删除个人规则"
          close={() => del(undefined)}
          change={() => ({ override: { ...removing, target: '' } })}
        >
          <p>
            {removing.host} → {removing.target}
          </p>
        </Edit>
      )}
    </div>
  )
}

function Query({ panel, initial }: { panel: Panel; initial: string }) {
  const [input, set] = useState(initial)
  const [subscription, select] = useState('')
  const [host, inspect] = useState(initial)
  const [error, report] = useState('')
  const [inbox, save] = useState(() => {
    try {
      return readHosts(localStorage.getItem('mio.inbox') ?? '[]')
    } catch {
      return []
    }
  })
  function update(items: string[]) {
    save(items)
    try {
      localStorage.setItem('mio.inbox', JSON.stringify(items))
    } catch {
      report('浏览器未允许存储，待处理列表仅本次有效。')
    }
  }
  function query(value: string, keep = false) {
    const normal = normalizeHost(value)
    if (!normal) {
      report('请输入有效域名或网页地址。')
      return
    }
    set(normal)
    report('')
    if (keep) {
      update([normal, ...inbox.filter((x) => x !== normal)])
      set('')
      inspect('')
    } else inspect(normal)
  }
  const { data } = panel
  return (
    <>
      {!!data.subscriptions.length && (
        <label className="field query-scope">
          推演范围
          <select value={subscription} onChange={(e) => select(e.target.value)}>
            <option value="">全部规则</option>
            {data.subscriptions.map((s) => (
              <option key={s.name} value={s.name}>
                {s.title || s.name}
              </option>
            ))}
          </select>
        </label>
      )}
      <form
        className="query"
        onSubmit={(e) => {
          e.preventDefault()
          query(input)
        }}
      >
        <div className="flex">
          <input
            data-focus
            aria-label="域名或网址"
            value={input}
            placeholder="输入域名或粘贴网址"
            onChange={(e) => {
              set(e.target.value)
              inspect('')
              report('')
            }}
          />
          <button className="primary">
            <Search size={16} />
            查询
          </button>
        </div>
        <div className="actions">
          <button type="button" className="text" onClick={() => query(input, true)}>
            <BookmarkPlus size={14} />
            存到待处理
          </button>
          <small>只提交域名，不发送路径和参数</small>
        </div>
        {error && <Notice>{error}</Notice>}
      </form>
      {host && (
        <Destination
          key={host + ':' + data.version + ':' + subscription}
          host={host}
          subscription={subscription}
          panel={panel}
        />
      )}
      {inbox.length > 0 && (
        <Section title="待处理" count={inbox.length}>
          <div className="table">
            {inbox.map((name) => (
              <div className="row" key={name}>
                <button className="text break" onClick={() => query(name)}>
                  {name}
                </button>
                <button
                  aria-label="移出待处理"
                  className="icon push"
                  onClick={() => update(inbox.filter((x) => x !== name))}
                >
                  <X size={15} />
                </button>
              </div>
            ))}
          </div>
        </Section>
      )}

      {data.drift.length > 0 && (
        <Section title="与预期不同的域名" count={data.drift.length}>
          <div className="table">
            {data.drift.map((e) => (
              <button
                className="row"
                key={e.host}
                onClick={() => {
                  query(e.host)
                  window.scrollTo(0, 0)
                }}
              >
                <Identity
                  icon={Globe}
                  tone="sand"
                  title={e.host}
                  detail={'预期 ' + (e.before || '兜底') + ' · 当前 ' + (e.after || '兜底')}
                />
                <ChevronRight size={16} />
              </button>
            ))}
          </div>
        </Section>
      )}
    </>
  )
}
