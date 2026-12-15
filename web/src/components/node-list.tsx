import {
  CopyOutlined,
  DownloadOutlined,
  FileTextOutlined,
  SearchOutlined,
  UnorderedListOutlined,
} from '@ant-design/icons'
import { Button, Collapse, Input, Select, Table, Tag } from 'antd'
import { useMemo, useState } from 'react'

import { api, title, type NodeInspection, type Status, type Subscription } from '../api.ts'
import { displayNames } from '../labels.ts'
import { ConnectionPath } from './connection-path.tsx'
import { Dialog, Notice, timestamp, useAction } from './ui.tsx'

import '../styles/sources.css'

export function CopyValue({
  text,
  label,
  multiline = false,
}: {
  text: string
  label: string
  multiline?: boolean
}) {
  const action = useAction()
  const [copied, mark] = useState(false)
  return (
    <div className="stack">
      <Input.TextArea
        readOnly
        autoComplete="off"
        spellCheck={false}
        aria-label={label}
        value={text}
        rows={multiline ? 18 : 3}
        className="input-code"
        onFocus={(e) => {
          if (!multiline) e.target.select()
        }}
      />
      <div className="actions">
        <Button
          icon={<CopyOutlined />}
          loading={action.busy}
          onClick={() =>
            void action.run(async () => {
              try {
                await navigator.clipboard.writeText(text)
                mark(true)
              } catch {
                throw new Error('浏览器未允许复制。请选中上面的文字手动复制。')
              }
            })
          }
        >
          {copied ? '已复制' : '复制' + label}
        </Button>
      </div>
      {action.failure}
    </div>
  )
}

function NodeGroups({ groups }: Pick<NodeInspection, 'groups'>) {
  return (
    <Collapse
      size="small"
      ghost
      items={groups.map((g) => ({
        key: g.name,
        label: (
          <span className="break">
            {g.name} · {g.mode} · {g.proxies.length} 项
          </span>
        ),
        children: <p className="break">{g.proxies.join(' · ')}</p>,
      }))}
    />
  )
}

const pageSize = 50

export function NodeList({ data }: { data: NodeInspection }) {
  const [exit, selectExit] = useState('')
  const firstVia = data.nodes.find((n) => n.via)
  const [query, search] = useState('')
  const [source, filter] = useState('')
  const [protocol, select] = useState('')
  const [page, setPage] = useState(1)
  const names = useMemo(() => displayNames(data.sources), [data.sources])
  const types = useMemo(() => [...new Set(data.nodes.map((n) => n.type))].sort(), [data.nodes])
  const q = query.trim().toLowerCase()
  const rows = useMemo(() => {
    if (!source && !protocol && !q) return data.nodes
    return data.nodes.filter(
      (n) =>
        (!source || n.source === source) &&
        (!protocol || n.type === protocol) &&
        (!q ||
          [n.name, n.server, n.port, n.type, n.via, names.get(n.source)].some((t) =>
            t?.toLowerCase().includes(q),
          )),
    )
  }, [data.nodes, names, source, protocol, q])
  return (
    <div className="stack node-inspection">
      <h3 aria-live="polite">
        {rows.length === data.nodes.length
          ? `${rows.length} 个节点`
          : `匹配 ${rows.length} / ${data.nodes.length} 个节点`}
        {firstVia && (
          <Button type="link" size="small" onClick={() => selectExit(firstVia.name)}>
            模拟前置代理
          </Button>
        )}
      </h3>
      {data.sources.map((s) => (
        <div key={s.name} className="break">
          <b>{title(s)}</b> · {s.count} 个节点{s.saved > 0 && ` · ${timestamp(s.saved)}`}
          {s.skipped > 0 && <Tag color="warning">{s.skipped} 行无法识别</Tag>}
          {s.failure && (
            <Notice>
              {s.failure}
              {s.count > 0 ? '，正在使用上次成功的结果。' : ''}
            </Notice>
          )}
        </div>
      ))}
      {!!data.nodes.length && (
        <>
          {exit && <ConnectionPath data={data} selected={exit} onSelect={selectExit} />}
          <div
            className="node-filters"
            onKeyDown={(event) => {
              if (event.key === 'Enter') event.preventDefault()
            }}
          >
            <Input
              type="search"
              prefix={<SearchOutlined />}
              allowClear
              placeholder="搜索名称、服务器、端口"
              aria-label="搜索节点"
              value={query}
              onChange={(e) => {
                search(e.target.value)
                setPage(1)
              }}
            />
            {data.sources.length > 1 && (
              <Select
                aria-label="按来源筛选"
                value={source}
                options={[
                  { value: '', label: '所有来源' },
                  ...Array.from(names, ([value, label]) => ({ value, label })),
                ]}
                onChange={(value) => {
                  filter(value)
                  setPage(1)
                }}
              />
            )}
            <Select
              aria-label="按协议筛选"
              value={protocol}
              options={[
                { value: '', label: '所有协议' },
                ...types.map((value) => ({ value, label: value })),
              ]}
              onChange={(value) => {
                select(value)
                setPage(1)
              }}
            />
          </div>
          <Table<NodeInspection['nodes'][number]>
            size="small"
            tableLayout="fixed"
            scroll={{ y: 'min(44vh, 420px)' }}
            rowKey={(n) => `${n.source}/${n.name}`}
            dataSource={rows}
            locale={{ emptyText: '没有匹配的节点，试试其他筛选条件。' }}
            pagination={{
              pageSize,
              current: page,
              onChange: setPage,
              hideOnSinglePage: true,
              showSizeChanger: false,
              simple: { readOnly: true },
            }}
            columns={[
              {
                title: '#',
                width: 46,
                align: 'right',
                render: (_, __, i) => <small>{(page - 1) * pageSize + i + 1}</small>,
              },
              {
                title: '节点 / 服务器',
                render: (_, n) => (
                  <div className="break">
                    <Button
                      className="path-link"
                      type="link"
                      size="small"
                      aria-label={`连接路径 ${n.name}`}
                      onClick={() => {
                        selectExit(n.name)
                        document
                          .querySelector('.ant-modal-body .node-inspection')
                          ?.scrollIntoView({ block: 'start' })
                      }}
                    >
                      {n.name}
                    </Button>
                    <small className="block">
                      {n.server || '无固定服务器'}
                      {n.port && ` · ${n.port}`}
                      {n.via && ` · 经 ${n.via}`}
                    </small>
                    {data.sources.length > 1 && (
                      <small className="block">来源 · {names.get(n.source)}</small>
                    )}
                  </div>
                ),
              },
              { title: '协议', width: 92, render: (_, n) => <Tag>{n.type}</Tag> },
            ]}
          />
        </>
      )}
      {!!data.groups.length && (
        <Collapse
          size="small"
          items={[
            {
              key: 'groups',
              label: `代理组 · ${data.groups.length}`,
              children: <NodeGroups groups={data.groups} />,
            },
          ]}
        />
      )}
    </div>
  )
}

export function NodeButton({
  item,
  kind,
}: {
  item: Status | Subscription
  kind: 'providers' | 'subscriptions'
}) {
  const [data, set] = useState<NodeInspection>()
  const action = useAction()
  return (
    <>
      <Button
        icon={<UnorderedListOutlined />}
        loading={action.busy}
        onClick={() =>
          void action.run(async () => set(await api<NodeInspection>(`nodes/${kind}/${item.name}`)))
        }
      >
        {action.busy ? '读取中…' : 'count' in item ? `查看节点 (${item.count})` : '查看节点'}
      </Button>
      {action.failure}
      {data && (
        <Dialog
          wide
          title={`${title(item)} · ${kind === 'providers' ? '来源节点' : '订阅节点'}`}
          close={() => set(undefined)}
        >
          <NodeList data={data} />
        </Dialog>
      )}
    </>
  )
}

export function ConfigButton({
  sub,
  draftKey,
}: {
  sub: Pick<Subscription, 'name' | 'title'>
  draftKey?: string
}) {
  const action = useAction()
  const [config, set] = useState<string>()
  return (
    <>
      <Button
        htmlType="button"
        icon={<FileTextOutlined />}
        loading={action.busy}
        onClick={() =>
          void action.run(async () =>
            set(
              draftKey
                ? await api<string>('preview/config', { key: draftKey, name: sub.name })
                : await api<string>(`subscription/${sub.name}/config`),
            ),
          )
        }
      >
        预览配置
      </Button>
      {action.failure}
      {config && (
        <Dialog title={title(sub) + ' · Mihomo YAML'} close={() => set(undefined)} wide>
          <div className="stack">
            <Notice>含节点凭据，请勿公开。</Notice>
            <CopyValue text={config} label="配置" multiline />
          </div>
        </Dialog>
      )}
    </>
  )
}

export function ProviderDownload({ item }: { item: Status }) {
  return (
    <Button
      type="text"
      title="下载节点"
      aria-label="下载节点"
      href={`/providers/${item.name}?dl=1`}
      icon={<DownloadOutlined />}
    />
  )
}
