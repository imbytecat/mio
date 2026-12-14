import { Tabs } from '@base-ui/react/tabs'
import { ArrowUpRight, Download, Layers, Link2, Plus, Server, Settings2 } from 'lucide-react'
import { useState } from 'react'
import useSWR from 'swr'

import { api, title, type Panel, type Subscription, type NodeInspection } from '../api.ts'
import { Devices } from '../components/devices.tsx'
import { Edit } from '../components/edit.tsx'
import { ConfigButton, NodeButton } from '../components/node-list.tsx'
import { fresh, SourceFields, trialLabel } from '../components/source-fields.tsx'
import { SourceRow } from '../components/source-row.tsx'
import { Editor } from '../components/subscription-editor.tsx'
import { Badge, Header, Notice } from '../components/ui.tsx'
import { navigate } from '../navigation.tsx'

function FirstSubscription({ panel, choose }: { panel: Panel; choose: () => void }) {
  const [source, set] = useState(fresh(panel))
  const [name, rename] = useState('我的订阅')
  return (
    <div className="start-card">
      <div className="split wrap">
        <h2>创建第一份订阅</h2>
        <button className="text" onClick={choose}>
          {panel.data.sources.length ? '选择已有来源' : '自选策略'}
          <ArrowUpRight size={15} />
        </button>
      </div>
      <Edit
        inline
        panel={panel}
        heading="创建订阅"
        close={() => set(fresh(panel))}
        label={trialLabel(source)}
        change={() => {
          const policy = panel.data.policies[0]
          if (!policy || !name.trim()) throw new Error('请填写订阅名称并选择策略')
          return {
            source: { ...source, title: name.trim() },
            subscription: { name: '', title: name.trim(), policy: policy.name, sources: [] },
            device: '我的设备',
          }
        }}
      >
        <SourceFields source={source} set={set} panel={panel} compact />
        <label className="field">
          订阅名称
          <input required value={name} onChange={(e) => rename(e.target.value)} />
        </label>
      </Edit>
    </div>
  )
}

function Groups({ sub }: { sub: Subscription }) {
  const {
    data: groups,
    error,
    isLoading,
  } = useSWR<NodeInspection['groups'], Error>(
    'groups/' + sub.name,
    async () => (await api<NodeInspection>(`nodes/subscriptions/${sub.name}`)).groups,
    { revalidateOnFocus: false, shouldRetryOnError: false, dedupingInterval: 0 },
  )
  return (
    <div className="stack">
      {isLoading && <small>正在读取代理组…</small>}
      {error && <Notice>{error.message}</Notice>}
      {groups && (
        <div className="table">
          {!groups.length && <div className="blank">暂无代理组</div>}
          {groups.map((g) => (
            <details className="group-preview" key={g.name}>
              <summary>
                {g.name} · {g.type} · {g.proxies.length} 项
              </summary>
              <p className="break">{g.proxies.join(' · ')}</p>
            </details>
          ))}
        </div>
      )}
    </div>
  )
}

export function Subscriptions({
  panel,
  selected,
  choose,
}: {
  panel: Panel
  selected: string
  choose: (s: string) => void
}) {
  const { data } = panel
  const [edit, set] = useState<Subscription>()
  const [remove, del] = useState<Subscription>()
  const sub = data.subscriptions.find((s) => s.name === selected) ?? data.subscriptions[0]
  const create = () => set({ name: '', policy: data.policies[0]?.name ?? '', sources: [] })
  const sources = sub?.sources.flatMap((n) => data.sources.filter((s) => s.name === n)) ?? []
  const count = sources.reduce((n, s) => n + s.count, 0)
  const problem = sources.filter((s) => s.failure || !s.count).length
  const links = data.links.filter((l) => l.kind === 'subscriptions' && l.name === sub?.name)
  const policy = data.policies.find((p) => p.name === sub?.policy)
  return (
    <>
      <Header title="订阅">
        {sub && (
          <div className="actions">
            <button className="btn" onClick={() => navigate('sources')}>
              <Server size={15} />
              节点来源
            </button>
            <button className="primary" onClick={create}>
              <Plus size={16} />
              创建订阅
            </button>
          </div>
        )}
      </Header>
      {!sub ? (
        <FirstSubscription panel={panel} choose={create} />
      ) : (
        <>
          <div className="subscription-head">
            <div className="split wrap">
              <div className="flex grow">
                <span className="tile mint">
                  <Layers size={21} />
                </span>
                <div className="subscription-picker">
                  {data.subscriptions.length > 1 ? (
                    <select
                      aria-label="切换订阅"
                      value={sub.name}
                      onChange={(e) => choose(e.target.value)}
                    >
                      {data.subscriptions.map((s) => (
                        <option key={s.name} value={s.name}>
                          {title(s)}
                          {data.subscriptions.some(
                            (other) => s !== other && title(s) === title(other),
                          )
                            ? ' · ' + s.name
                            : ''}
                        </option>
                      ))}
                    </select>
                  ) : (
                    <h2 className="break">{title(sub)}</h2>
                  )}
                  <small>
                    {count} 个节点 · {sources.length} 个来源 · {policy && title(policy)}
                  </small>
                </div>
              </div>
              <Badge warn={!!problem}>
                {!count ? '暂无节点' : problem ? `${problem} 个来源异常` : '正常'}
              </Badge>
            </div>
            <div className="actions">
              <button className="primary" onClick={() => set(sub)}>
                <Settings2 size={15} />
                编辑订阅
              </button>
              <NodeButton item={sub} kind="subscriptions" />
              <ConfigButton sub={sub} />
              <a className="btn" href={`/subscriptions/${sub.name}?dl=1`}>
                <Download size={15} />
                下载配置
              </a>
              <button type="button" className="text bad push" onClick={() => del(sub)}>
                删除订阅
              </button>
            </div>
          </div>
          <Tabs.Root className="workspace" defaultValue="sources" key={sub.name}>
            <Tabs.List className="tabs" aria-label="订阅内容">
              <Tabs.Tab value="sources">
                <Server size={15} />
                节点来源 <span>{sources.length}</span>
              </Tabs.Tab>
              <Tabs.Tab value="groups">
                <Layers size={15} />
                代理组
              </Tabs.Tab>
              <Tabs.Tab value="share">
                <Link2 size={15} />
                分享链接 <span>{links.length}</span>
              </Tabs.Tab>
            </Tabs.List>
            <Tabs.Panel value="sources">
              <div className="table">
                {sources.map((s) => (
                  <SourceRow panel={panel} item={s} key={s.name} compact />
                ))}
              </div>
            </Tabs.Panel>
            <Tabs.Panel value="groups">
              <Groups sub={sub} key={data.version} />
            </Tabs.Panel>
            <Tabs.Panel value="share">
              <Devices panel={panel} name={sub.name} kind="subscriptions" heading="分享链接" />
            </Tabs.Panel>
          </Tabs.Root>
        </>
      )}
      {edit && <Editor panel={panel} sub={edit} close={() => set(undefined)} />}
      {remove && (
        <Edit
          panel={panel}
          heading="删除订阅"
          close={() => del(undefined)}
          change={() => ({ removeSubscription: remove.name })}
        >
          <Notice>「{title(remove)}」及其全部分享链接将被删除。节点来源保留。</Notice>
        </Edit>
      )}
    </>
  )
}
