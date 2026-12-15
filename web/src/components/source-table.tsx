import {
  CheckOutlined,
  CloudServerOutlined,
  DeleteOutlined,
  EditOutlined,
  LinkOutlined,
  PlusOutlined,
  ReloadOutlined,
} from '@ant-design/icons'
import { Button, Card, Flex, Grid, Table, Typography, type TableColumnsType } from 'antd'
import { useState } from 'react'

import { api, title, type Panel, type Status, type Source, type Subscription } from '../api.ts'
import { displayNames } from '../labels.ts'
import { ShareButton } from './devices.tsx'
import { Edit } from './edit.tsx'
import { CopyValue, NodeButton, ProviderDownload } from './node-list.tsx'
import { SourceFields, trialLabel } from './source-fields.tsx'
import { StatusBadge } from './source-status.tsx'
import { Editor } from './subscription-editor.tsx'
import { Dialog, Identity, Notice, timestamp, useAction } from './ui.tsx'

import '../styles/sources.css'

export function UpstreamLink({
  name,
  label,
  kind,
}: {
  name: string
  label: string
  kind: 'source' | 'rules'
}) {
  const [url, reveal] = useState('')
  const action = useAction()
  const caption = kind === 'source' ? '上游订阅地址' : '上游规则集地址'
  return (
    <>
      <Button
        type="text"
        size="small"
        icon={<LinkOutlined />}
        title={caption}
        aria-label={caption + ' · ' + label}
        loading={action.busy}
        onClick={() =>
          void action.run(async () => {
            reveal(
              kind === 'source'
                ? await api<string>(`source/${name}/url`)
                : (await api<{ url: string }>(`rules/${name}`)).url,
            )
          })
        }
      />
      {(url || action.failure) && (
        <Dialog
          title={label + ' · ' + caption}
          close={() => {
            reveal('')
            action.clear()
          }}
        >
          <div className="stack">
            {action.failure}
            {url && (
              <>
                <Notice>地址可能含访问令牌，请勿转发。</Notice>
                <CopyValue text={url} label="地址" />
              </>
            )}
          </div>
        </Dialog>
      )}
    </>
  )
}

export function Refresh({
  panel,
  name,
  kind,
}: {
  panel: Panel
  name?: string
  kind: 'rules' | 'providers'
}) {
  const action = useAction()
  const [done, mark] = useState(false)
  const compact = kind === 'providers' && !!name
  const label = action.busy ? '刷新中…' : done ? '已刷新' : name ? '刷新' : '全部刷新'
  return (
    <>
      <Button
        type={compact ? 'text' : 'default'}
        icon={done ? <CheckOutlined /> : <ReloadOutlined />}
        loading={action.busy}
        title={label}
        aria-label={label}
        onClick={() =>
          void action.run(async () => {
            mark(false)
            await api('refresh', name ? { name } : { kind })
            const s = await panel.reload()
            const failed = (kind === 'rules' ? s.rules : s.sources).filter(
              (r) => (!name || r.name === name) && r.failure,
            )
            if (!failed.length) mark(true)
          })
        }
      >
        {!compact && label}
      </Button>
      {action.failure}
    </>
  )
}

export function SourceTable({
  panel,
  items,
  compact = false,
}: {
  panel: Panel
  items: Status[]
  compact?: boolean
}) {
  const { data } = panel
  const { lg: desktop } = Grid.useBreakpoint()
  const [draft, set] = useState<Source>()
  const [removeItem, remove] = useState<Status>()
  const [sub, compose] = useState<Subscription>()
  const [selected, select] = useState<Status>()
  const action = useAction()
  const uses = new Map<string, Subscription[]>()
  for (const subscription of data.subscriptions) {
    for (const id of subscription.sources) {
      const links = uses.get(id)
      if (links) links.push(subscription)
      else uses.set(id, [subscription])
    }
  }
  const names = displayNames(data.sources)
  const subscriptions = displayNames(data.subscriptions)
  const adapters = new Map(data.adapters.map((a) => [a.name, a]))
  const roles = new Map(data.roles.map((role) => [role.name, title(role)]))
  function nameCell(item: Status) {
    const adapter = adapters.get(item.adapter)
    const name = names.get(item.name) ?? title(item)
    return (
      <>
        <Identity
          icon={CloudServerOutlined}
          tone="mint"
          title={
            <span className="provider-label">
              <span className="break">{name}</span>
              {adapter?.kind === 'url' && (
                <UpstreamLink label={name} name={item.name} kind="source" />
              )}
            </span>
          }
          detail={[item.preset === 'justmysocks' ? 'JMS' : adapter?.title, roles.get(item.role)]
            .filter(Boolean)
            .join(' · ')}
        />
        {item.failure && (
          <div className="inset">
            <Notice>{item.failure}</Notice>
          </div>
        )}
      </>
    )
  }
  function dependencies(item: Status) {
    const used = uses.get(item.name) ?? []
    return (
      <Flex gap={4} wrap align="center" className="provider-deps">
        {used.length ? (
          used.map((d) => (
            <Button
              key={d.name}
              size="small"
              type="link"
              onClick={() => panel.openSubscription(d.name)}
            >
              {subscriptions.get(d.name)}
            </Button>
          ))
        ) : (
          <Typography.Text type="secondary">未使用</Typography.Text>
        )}
        <Button
          size="small"
          type="text"
          title="加入订阅"
          aria-label={`加入订阅 ${title(item)}`}
          icon={<PlusOutlined />}
          onClick={() => select(item)}
        />
      </Flex>
    )
  }
  function controls(item: Status) {
    return (
      <Flex className="provider-actions" gap={2} wrap align="center">
        <Button
          type="text"
          title="编辑来源"
          aria-label={`编辑来源 ${title(item)}`}
          disabled={action.busy}
          icon={<EditOutlined />}
          onClick={() => void action.run(async () => set(await api<Source>('source/' + item.name)))}
        />
        {item.adapter !== 'nodes' && <Refresh panel={panel} name={item.name} kind="providers" />}
        {!compact && (
          <>
            <ShareButton
              panel={panel}
              kind="providers"
              name={item.name}
              label={title(item)}
              compact
            />
            <ProviderDownload item={item} />
            <Button
              type="text"
              danger
              title="删除来源"
              aria-label={`删除来源 ${title(item)}`}
              icon={<DeleteOutlined />}
              onClick={() => remove(item)}
            />
          </>
        )}
      </Flex>
    )
  }
  const columns: TableColumnsType<Status> = [
    { title: '节点来源', key: 'source', render: (_, item) => nameCell(item) },
    {
      title: '节点',
      key: 'nodes',
      width: 135,
      render: (_, item) => <NodeButton item={item} kind="providers" />,
    },
    {
      title: '状态',
      key: 'status',
      width: 134,
      render: (_, item) => (
        <Flex vertical gap={4} align="start">
          <StatusBadge s={item} />
          {item.saved > 0 && <small>{timestamp(item.saved)}</small>}
        </Flex>
      ),
    },
  ]
  if (!compact)
    columns.push({
      title: '关联订阅',
      key: 'links',
      width: '21%',
      render: (_, item) => dependencies(item),
    })
  columns.push({
    title: '操作',
    key: 'actions',
    width: compact ? 110 : 225,
    align: 'right',
    render: (_, item) => controls(item),
  })
  const s = removeItem ?? selected
  const label = s ? title(s) : ''
  const deps = uses.get(draft?.name ?? s?.name ?? '') ?? []
  return (
    <>
      {action.failure}
      {desktop ? (
        <Table<Status>
          size="middle"
          className="source-table"
          columns={columns}
          dataSource={items}
          rowKey="name"
          tableLayout="fixed"
          pagination={{
            hideOnSinglePage: true,
            defaultPageSize: 15,
            showSizeChanger: true,
            pageSizeOptions: [15, 30, 50],
          }}
        />
      ) : (
        <Flex vertical gap={12}>
          {items.map((item) => (
            <Card key={item.name} size="small" className="provider-item" aria-label={title(item)}>
              <Flex vertical gap={12}>
                <Flex align="center" justify="space-between" gap={8}>
                  <div className="grow">{nameCell(item)}</div>
                  <StatusBadge s={item} />
                </Flex>
                {!compact && dependencies(item)}
                {item.saved > 0 && <small>更新于 {timestamp(item.saved)}</small>}
                <Flex justify="space-between" align="center" gap={4} wrap>
                  <NodeButton item={item} kind="providers" />
                  {controls(item)}
                </Flex>
              </Flex>
            </Card>
          ))}
        </Flex>
      )}
      {draft && (
        <Edit
          panel={panel}
          heading={'编辑来源 · ' + title(draft)}
          close={() => set(undefined)}
          label={trialLabel(draft)}
          change={() => ({ source: draft })}
          wide
        >
          <SourceFields panel={panel} source={draft} set={set} />
          {!!deps.length && <small>影响订阅 · {deps.map(title).join('、')}</small>}
        </Edit>
      )}
      {removeItem && deps.length > 0 && (
        <Dialog title={'无法删除 · ' + label} close={() => remove(undefined)}>
          <div className="stack">
            <p>请先在以下订阅中移除或替换此来源。</p>
            {deps.map((d) => (
              <Button
                icon={<EditOutlined />}
                key={d.name}
                className="provider-choice"
                onClick={() => {
                  remove(undefined)
                  compose(d)
                }}
              >
                编辑订阅 · {title(d)}
              </Button>
            ))}
          </div>
        </Dialog>
      )}
      {removeItem && !deps.length && (
        <Edit
          panel={panel}
          heading="删除来源"
          close={() => remove(undefined)}
          change={() => ({ removeSource: removeItem.name })}
        >
          <Notice>将删除「{label}」及其分享链接。</Notice>
        </Edit>
      )}
      {selected && (
        <Dialog title={label + ' · 加入订阅'} close={() => select(undefined)}>
          <div className="stack">
            <Button
              type="primary"
              icon={<PlusOutlined />}
              onClick={() => {
                select(undefined)
                compose({
                  name: '',
                  title: label,
                  sources: [selected.name],
                  policy: data.policies[0]?.name ?? '',
                })
              }}
            >
              创建新订阅
            </Button>
            {data.subscriptions
              .filter((x) => !x.sources.includes(selected.name))
              .map((d) => (
                <Button
                  key={d.name}
                  className="provider-choice"
                  onClick={() => {
                    select(undefined)
                    compose({ ...d, sources: [...d.sources, selected.name] })
                  }}
                >
                  {subscriptions.get(d.name)}
                </Button>
              ))}
          </div>
        </Dialog>
      )}
      {sub && <Editor panel={panel} sub={sub} close={() => compose(undefined)} />}
    </>
  )
}
