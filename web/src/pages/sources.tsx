import { Plus, Search, Server } from 'lucide-react'
import { useState } from 'react'

import { title, type Panel, type Source } from '../api.ts'
import { Edit } from '../components/edit.tsx'
import { fresh, SourceFields, trialLabel } from '../components/source-fields.tsx'
import { Refresh, SourceRow } from '../components/source-row.tsx'
import { Header, Section } from '../components/ui.tsx'

export function Sources({ panel }: { panel: Panel }) {
  const { sources } = panel.data
  const [draft, set] = useState<Source>()
  const [query, search] = useState('')
  const [filter, choose] = useState('')
  const kinds = new Map(panel.data.adapters.map((a) => [a.name, a]))
  const term = query.trim().toLowerCase()
  const items = sources.filter((s) => {
    const adapter = kinds.get(s.adapter)
    if (filter === 'failed' && !s.failure) return false
    if (filter === 'unused' && panel.data.subscriptions.some((sub) => sub.sources.includes(s.name)))
      return false
    if (filter && filter !== 'failed' && filter !== 'unused' && adapter?.kind !== filter)
      return false
    return [s.name, title(s), s.preset, adapter?.title, s.adapter].some((v) =>
      v?.toLowerCase().includes(term),
    )
  })
  const add = (
    <button className="primary" onClick={() => set(fresh(panel))}>
      <Plus size={16} />
      添加来源
    </button>
  )
  return (
    <>
      <Header
        title="代理"
        caption={`${sources.length} 个来源 · ${sources.reduce((n, s) => n + s.count, 0)} 个节点`}
      >
        {!!sources.length && add}
      </Header>
      {!sources.length ? (
        <div className="empty-action">
          <Server size={26} />
          <h2>还没有节点来源</h2>
          {add}
        </div>
      ) : (
        <>
          <div className="filters">
            <label className="find">
              <Search size={16} />
              <input
                type="search"
                aria-label="搜索来源"
                placeholder="搜索来源"
                value={query}
                onChange={(e) => search(e.target.value)}
              />
            </label>
            <select aria-label="筛选来源" value={filter} onChange={(e) => choose(e.target.value)}>
              <option value="">全部来源</option>
              <option value="failed">更新失败</option>
              <option value="unused">未加入订阅</option>
              <option value="url">订阅链接</option>
              <option value="nodes">自定义节点</option>
              <option value="account">服务商账号</option>
            </select>
            {sources.some((s) => s.adapter !== 'nodes') && (
              <Refresh panel={panel} kind="providers" />
            )}
          </div>
          <Section title={filter || query ? '筛选结果' : '全部来源'} count={items.length}>
            <div className="table">
              {items.map((s) => (
                <SourceRow key={s.name} item={s} panel={panel} />
              ))}
              {!items.length && <div className="blank">没有匹配的来源</div>}
            </div>
          </Section>
        </>
      )}
      {draft && (
        <Edit
          panel={panel}
          heading="添加节点来源"
          preserveNew
          close={() => set(undefined)}
          change={() => ({ source: draft })}
          label={trialLabel(draft)}
          wide
        >
          <SourceFields panel={panel} source={draft} set={set} />
        </Edit>
      )}
    </>
  )
}
