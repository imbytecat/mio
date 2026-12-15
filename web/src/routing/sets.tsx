import { PlusOutlined, SearchOutlined } from '@ant-design/icons'
import { Button, Card, Empty, Flex, Input, Select, Table, Tag } from 'antd'
import { useState } from 'react'

import { title, type Panel, type RuleSet } from '../api.ts'
import { ShareButton } from '../components/devices.tsx'
import { Edit } from '../components/edit.tsx'
import { Refresh, UpstreamLink } from '../components/source-table.tsx'

export function RemoteSettings({ panel }: { panel: Panel }) {
  const [switching, toggle] = useState(false)
  const { refresh } = panel.data
  const local = refresh.localRulesOnly
  return (
    <>
      <Button onClick={() => toggle(true)}>{local ? '启用远程规则' : '停用远程规则'}</Button>
      {!local && <Refresh panel={panel} kind="rules" />}
      {switching && (
        <Edit
          heading={local ? '启用远程规则' : '停用远程规则'}
          panel={panel}
          close={() => toggle(false)}
          change={() => ({ refresh: { ...refresh, localRulesOnly: !local } })}
        >
          <p>{local ? '刷新或下载配置时将请求远程列表。' : '将清空远程快照，保留规则集地址。'}</p>
        </Edit>
      )}
    </>
  )
}

export function RuleLibrary({
  panel,
  edit,
  remove,
  useSet,
}: {
  panel: Panel
  edit: (name: string) => void
  remove: (name: string) => void
  useSet: (name: string) => void
}) {
  const { data } = panel
  const [query, search] = useState('')
  const [filter, select] = useState('all')
  const refs = new Map<string, string[]>()
  for (const section of data.sections)
    for (const rule of section.routes ?? []) {
      if (!rule.set) continue
      const list = refs.get(rule.set) ?? []
      list.push(rule.target)
      refs.set(rule.set, list)
    }
  const term = query.trim().toLowerCase()
  const items = data.sets.filter((s) => {
    if (
      (filter === 'unused' && refs.has(s.name)) ||
      (filter === 'local' && s.format) ||
      (filter === 'remote' && !s.format)
    )
      return false
    return (
      !term ||
      [s.title, s.name, s.rules, s.note, ...(refs.get(s.name) ?? [])].some((v) =>
        v?.toLowerCase().includes(term),
      )
    )
  })
  return (
    <Card size="small" className="rule-library">
      <Flex wrap gap={8} className="library-filters">
        <Input
          className="grow"
          aria-label="查找规则集合"
          prefix={<SearchOutlined />}
          placeholder="搜索集合、条件或出口"
          value={query}
          onChange={(e) => search(e.target.value)}
          allowClear
        />
        <Select
          aria-label="规则集合范围"
          value={filter}
          onChange={select}
          options={[
            { value: 'all', label: '全部集合' },
            { value: 'local', label: '本地' },
            { value: 'remote', label: '远程' },
            { value: 'unused', label: '未引用' },
          ]}
        />
        <RemoteSettings panel={panel} />
      </Flex>
      <Table<RuleSet>
        size="small"
        rowKey="name"
        dataSource={items}
        pagination={{ pageSize: 15, hideOnSinglePage: true, showSizeChanger: false }}
        locale={{ emptyText: <Empty description="没有匹配的规则集合" /> }}
        columns={[
          {
            title: '规则集合',
            render: (_, set) => <SetName item={set} panel={panel} edit={edit} />,
          },
          {
            title: '路由引用',
            responsive: ['md'],
            render: (_, s) => {
              const names = refs.get(s.name)
              return names ? (
                <span className="break">
                  {names.length} 处 · {names.join('、')}
                </span>
              ) : (
                <Tag>未引用</Tag>
              )
            },
          },
          {
            title: '操作',
            render: (_, s) => (
              <Flex align="center" gap={4} wrap>
                <Button size="small" icon={<PlusOutlined />} onClick={() => useSet(s.name)}>
                  引用
                </Button>
                <Button size="small" type="link" onClick={() => edit(s.name)}>
                  编辑
                </Button>
                {s.format && !data.refresh.localRulesOnly && (
                  <Refresh panel={panel} kind="rules" name={s.name} />
                )}
                <ShareButton panel={panel} kind="rules" name={s.name} label={title(s)} compact />
                <Button size="small" type="text" danger onClick={() => remove(s.name)}>
                  删除
                </Button>
              </Flex>
            ),
          },
        ]}
      />
    </Card>
  )
}

export function SetName({
  panel,
  item,
  edit,
}: {
  panel: Panel
  item: RuleSet
  edit: (name: string) => void
}) {
  const status = panel.data.rules.find((r) => r.name === item.name)
  const origin = { custom: '自建', preset: '预置', modified: '预置 · 已改' }[item.origin]
  const count = item.format
    ? status?.count
    : item.rules.split('\n').filter((line) => line.trim() && !/^\s*(#|\/\/)/.test(line)).length
  const state =
    item.format && panel.data.refresh.localRulesOnly
      ? '已停用'
      : status?.failure
        ? '刷新失败'
        : count
          ? `${count} 条`
          : '待刷新'
  return (
    <div className="route-condition">
      <div className="flex route-name-line">
        <Button
          className="route-name"
          type="link"
          title="编辑规则集"
          onClick={() => edit(item.name)}
        >
          {title(item)}
        </Button>
        {item.format && <UpstreamLink label={title(item)} name={item.name} kind="rules" />}
      </div>
      <div className="row-meta">
        <Tag color={{ custom: 'processing', modified: 'success', preset: 'default' }[item.origin]}>
          {origin}
        </Tag>
        <small>
          {item.format ? '远程' : '本地'} · {state}
        </small>
      </div>
      {status?.failure && <small className="bad block">{status.failure}</small>}
    </div>
  )
}
