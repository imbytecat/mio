import {
  BookOutlined,
  ClockCircleOutlined,
  CloseOutlined,
  GlobalOutlined,
  PlusOutlined,
  RightOutlined,
  SearchOutlined,
} from '@ant-design/icons'
import { Button, Checkbox, Input, Select, Tag, Tabs } from 'antd'
import { useRef, useState } from 'react'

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
import { RuleLibrary } from '../routing/sets.tsx'
import { Template } from '../routing/template.tsx'

import '../styles/routing.css'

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
  const [library, switchView] = useState(false)
  const [set, pick] = useState<RuleDetails | 'new'>()
  const [remove, del] = useState<{ name: string; route?: RouteEdit }>()
  const [tool, show] = useState<'query' | 'template'>()
  const action = useAction()
  const editSet = (name: string) =>
    void action.run(async () => pick(await api<RuleDetails>('rules/' + name)))
  if (quick) return <Query panel={panel} initial={initial} />
  return (
    <>
      <Header title="分流">
        <div className="actions routing-actions">
          <Button icon={<SearchOutlined />} onClick={() => show('query')}>
            查域名
          </Button>
          <Button onClick={() => show('template')}>分流模板</Button>
          <Button
            type={library ? 'primary' : 'default'}
            icon={<PlusOutlined />}
            onClick={() => pick('new')}
          >
            添加规则集合
          </Button>
          <Button
            type={library ? 'default' : 'primary'}
            icon={<PlusOutlined />}
            onClick={() => edit({ action: 'insert', index: 0, section: defaultSection(data) })}
          >
            添加规则
          </Button>
        </div>
      </Header>
      {action.failure}
      <Tabs
        destroyOnHidden
        activeKey={library ? 'library' : 'routes'}
        onChange={(key) => switchView(key === 'library')}
        items={[
          {
            key: 'routes',
            label: '路由规则',
            children: (
              <Routes
                panel={panel}
                open={edit}
                editSet={editSet}
                removeSet={del}
                personal={(q) => <Personal query={q} panel={panel} />}
              />
            ),
          },
          {
            key: 'library',
            label: `规则集合 · ${data.sets.length}`,
            children: (
              <RuleLibrary
                panel={panel}
                edit={editSet}
                remove={(name) => del({ name })}
                useSet={(name) =>
                  edit({ action: 'insert', index: 0, section: defaultSection(data), set: name })
                }
              />
            ),
          },
        ]}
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
          {...(set === 'new' ? { standalone: library } : { current: set })}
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
        <Button
          type="link"
          size="small"
          className="push"
          icon={<PlusOutlined />}
          onClick={() => {
            lock(false)
            set({ host: '', target: 'DIRECT', expiresAt: 0, includeSubdomains: false })
          }}
        >
          添加个人规则
        </Button>
      </div>
      <div>
        {rows.map((o) => (
          <div className="row wrap" key={o.host}>
            <Identity
              icon={o.expiresAt ? ClockCircleOutlined : GlobalOutlined}
              title={
                <>
                  {o.host} <Tag>个人</Tag>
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
              <Button
                type="link"
                size="small"
                onClick={() => {
                  lock(true)
                  set(o)
                }}
              >
                编辑
              </Button>
              <Button type="text" danger size="small" onClick={() => del(o)}>
                删除
              </Button>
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
            <Input
              data-focus
              required
              autoComplete="off"
              spellCheck={false}
              readOnly={previous}
              value={draft.host}
              placeholder="example.com"
              onChange={(e) => set({ ...draft, host: e.target.value })}
            />
          </label>
          <div className="field">
            目标出口
            <Select
              aria-label="目标出口"
              showSearch
              value={draft.target}
              options={targets(data)}
              onChange={(target) => set({ ...draft, target })}
            />
          </div>
          <Checkbox
            checked={draft.includeSubdomains}
            onChange={(e) => set({ ...draft, includeSubdomains: e.target.checked })}
          >
            包括子域名
          </Checkbox>
          <Checkbox
            checked={!!draft.expiresAt}
            onChange={(e) =>
              set({
                ...draft,
                expiresAt: e.target.checked ? Math.floor(Date.now() / 1000) + 1800 : 0,
              })
            }
          >
            {draft.expiresAt ? timestamp(draft.expiresAt) + ' 到期' : '30 分钟后到期'}
          </Checkbox>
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
  const form = useRef<HTMLFormElement>(null)
  const [input, set] = useState(() => normalizeHost(initial))
  const [subscription, select] = useState('')
  const [host, inspect] = useState(input)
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
    } else {
      inspect(normal)
      form.current?.scrollIntoView({ block: 'nearest' })
    }
  }
  const { data } = panel
  return (
    <>
      {!!data.subscriptions.length && (
        <div className="field query-scope">
          推演范围
          <Select
            aria-label="推演范围"
            value={subscription}
            onChange={select}
            options={[
              { value: '', label: '全部规则' },
              ...data.subscriptions.map((s) => ({ value: s.name, label: s.title || s.name })),
            ]}
          />
        </div>
      )}
      <form
        ref={form}
        className="route-query"
        onSubmit={(e) => {
          e.preventDefault()
          query(input)
        }}
      >
        <div className="flex">
          <Input
            data-focus
            allowClear
            autoComplete="off"
            spellCheck={false}
            aria-label="域名或网址"
            value={input}
            placeholder="输入域名或粘贴网址"
            onChange={(e) => {
              set(e.target.value)
              inspect('')
              report('')
            }}
          />
          <Button type="primary" htmlType="submit" icon={<SearchOutlined />}>
            查询
          </Button>
        </div>
        <div className="actions">
          <Button
            type="link"
            size="small"
            icon={<BookOutlined />}
            onClick={() => query(input, true)}
          >
            存到待处理
          </Button>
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
                <Button type="link" className="route-name" onClick={() => query(name)}>
                  {name}
                </Button>
                <Button
                  type="text"
                  aria-label="移出待处理"
                  className="push"
                  icon={<CloseOutlined />}
                  onClick={() => update(inbox.filter((x) => x !== name))}
                />
              </div>
            ))}
          </div>
        </Section>
      )}

      {data.drift.length > 0 && (
        <Section title="与预期不同的域名" count={data.drift.length}>
          <div className="table">
            {data.drift.map((e) => (
              <Button
                type="text"
                block
                className="route-drift"
                key={e.host}
                onClick={() => query(e.host)}
              >
                <Identity
                  icon={GlobalOutlined}
                  tone="sand"
                  title={e.host}
                  detail={'预期 ' + (e.before || '兜底') + ' · 当前 ' + (e.after || '兜底')}
                />
                <RightOutlined />
              </Button>
            ))}
          </div>
        </Section>
      )}
    </>
  )
}
