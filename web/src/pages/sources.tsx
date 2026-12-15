import { PlusOutlined, SearchOutlined } from '@ant-design/icons'
import { Button, Card, Empty, Input, Select } from 'antd'
import { useState } from 'react'

import { title, type Panel, type Source } from '../api.ts'
import { Edit } from '../components/edit.tsx'
import { fresh, namedSource, SourceFields, trialLabel } from '../components/source-fields.tsx'
import { Refresh, SourceTable } from '../components/source-table.tsx'
import { Header } from '../components/ui.tsx'

const filters = [
  { value: '', label: '全部来源' },
  { value: 'failed', label: '更新失败' },
  { value: 'unused', label: '未加入订阅' },
  { value: 'url', label: '订阅链接' },
  { value: 'nodes', label: '自定义节点' },
  { value: 'account', label: '服务商账号' },
]

export function Sources({ panel }: { panel: Panel }) {
  const { sources, subscriptions, adapters } = panel.data
  const [draft, set] = useState<Source>()
  const [query, search] = useState('')
  const [filter, choose] = useState('')
  const term = query.trim().toLowerCase()
  const filtered = !!(filter || term)
  const items = filtered
    ? sources.filter((s) => {
        if (filter === 'failed' && !s.failure) return false
        if (filter === 'unused' && subscriptions.some((sub) => sub.sources.includes(s.name)))
          return false
        const adapter = adapters.find((a) => a.name === s.adapter)
        if (filter && filter !== 'failed' && filter !== 'unused' && adapter?.kind !== filter)
          return false
        return (
          !term ||
          [s.name, title(s), s.preset, adapter?.title, s.adapter].some((v) =>
            v?.toLowerCase().includes(term),
          )
        )
      })
    : sources
  const add = (
    <Button type="primary" icon={<PlusOutlined />} onClick={() => set(fresh(panel))}>
      添加来源
    </Button>
  )
  return (
    <>
      <Header
        title="代理集合"
        caption={`${sources.length} 个来源 · ${sources.reduce((n, s) => n + s.count, 0)} 个节点`}
      >
        {!!sources.length && add}
      </Header>
      <Card size="small" className="provider-list">
        {!sources.length ? (
          <Empty description="还没有节点来源">{add}</Empty>
        ) : (
          <>
            <div className="provider-filters">
              <Input
                type="search"
                prefix={<SearchOutlined />}
                allowClear
                aria-label="搜索来源"
                placeholder="搜索来源"
                value={query}
                onChange={(e) => search(e.target.value)}
              />
              <Select aria-label="筛选来源" value={filter} onChange={choose} options={filters} />
              {sources.some((s) => s.adapter !== 'nodes') && (
                <Refresh panel={panel} kind="providers" />
              )}
            </div>
            {filtered && <small role="status">筛选结果 · {items.length} 个来源</small>}
            {!!items.length && <SourceTable panel={panel} items={items} />}
            {!items.length && (
              <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="没有匹配的来源">
                <Button
                  onClick={() => {
                    search('')
                    choose('')
                  }}
                >
                  清除筛选
                </Button>
              </Empty>
            )}
          </>
        )}
      </Card>
      {draft && (
        <Edit
          panel={panel}
          heading="添加节点来源"
          preserveNew
          close={() => set(undefined)}
          change={() => ({ source: namedSource(draft, panel) })}
          label={trialLabel(draft)}
          wide
        >
          <SourceFields panel={panel} source={draft} set={set} />
        </Edit>
      )}
    </>
  )
}
