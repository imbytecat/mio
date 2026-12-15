import { Button, Tag } from 'antd'
import { useState } from 'react'

import { title, type Panel, type RuleSet } from '../api.ts'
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
