import {
  ClusterOutlined,
  DatabaseOutlined,
  DeleteOutlined,
  DownloadOutlined,
  EditOutlined,
  PlusOutlined,
  UploadOutlined,
} from '@ant-design/icons'
import { Button, Card, Collapse, Empty, Select, Skeleton, Tabs, Tag } from 'antd'
import { useState } from 'react'
import useSWR from 'swr'

import { api, title, type Panel, type Subscription, type NodeInspection } from '../api.ts'
import { Devices } from '../components/devices.tsx'
import { Edit } from '../components/edit.tsx'
import { ConfigButton, NodeButton } from '../components/node-list.tsx'
import { SourceTable } from '../components/source-table.tsx'
import { Editor } from '../components/subscription-editor.tsx'
import { Badge, Header, Notice } from '../components/ui.tsx'
import { displayNames } from '../labels.ts'
import { navigate } from '../navigation.tsx'

function Members({ names }: { names: string[] }) {
  return <div className="break">{names.join(' · ') || '暂无成员'}</div>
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
  if (error) return <Notice>{error.message}</Notice>
  if (isLoading) return <Skeleton active title={false} />
  if (!groups?.length)
    return <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无代理组" />
  return (
    <Collapse
      size="small"
      items={groups.map((group) => ({
        key: group.name,
        label: <strong className="break">{group.name}</strong>,
        extra: (
          <div className="flex">
            <Tag>{group.type === 'select' ? '手动选择' : '自动测速'}</Tag>
            <small>{group.proxies.length} 项</small>
          </div>
        ),
        children: <Members names={group.proxies} />,
      }))}
    />
  )
}

function subscriptionOptions(items: Subscription[]) {
  return Array.from(displayNames(items), ([value, label]) => ({ value, label }))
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
  const create = () =>
    set({
      name: '',
      title: '我的配置',
      policy: data.policies[0]?.name ?? '',
      sources: data.sources.map((s) => s.name),
    })
  const byName = new Map(data.sources.map((s) => [s.name, s]))
  const sources = []
  let count = 0
  let problem = 0
  for (const name of sub?.sources ?? []) {
    const item = byName.get(name)
    if (!item) continue
    sources.push(item)
    count += item.count
    if (item.failure || !item.count) problem++
  }
  let links = 0
  for (const link of data.links) {
    if (link.kind === 'subscriptions' && link.name === sub?.name) links++
  }
  const policy = data.policies.find((p) => p.name === sub?.policy)
  return (
    <>
      <Header title="配置订阅">
        {sub && (
          <div className="actions">
            <Button icon={<DatabaseOutlined />} onClick={() => navigate('sources')}>
              节点来源
            </Button>
            <Button type="primary" icon={<PlusOutlined />} onClick={create}>
              生成配置
            </Button>
          </div>
        )}
      </Header>
      {!sub ? (
        <Card>
          <Empty
            image={Empty.PRESENTED_IMAGE_SIMPLE}
            description={
              <div className="stack dense">
                <strong>还没有配置</strong>
                <small>
                  {data.sources.length} 个来源 · {data.groups.length} 个代理组 ·{' '}
                  {data.sections.length} 个分流组
                </small>
              </div>
            }
          >
            <div className="actions subscription-start">
              {!data.sources.length && (
                <Button icon={<DatabaseOutlined />} onClick={() => navigate('sources')}>
                  先添加代理
                </Button>
              )}
              <Button type="primary" icon={<PlusOutlined />} onClick={create}>
                生成配置
              </Button>
            </div>
          </Empty>
        </Card>
      ) : (
        <>
          <Card size="small" key={sub.name}>
            <div className="stack">
              <div className="split">
                {data.subscriptions.length > 1 ? (
                  <Select
                    className="subscription-picker"
                    aria-label="切换订阅"
                    size="large"
                    value={sub.name}
                    onChange={choose}
                    options={subscriptionOptions(data.subscriptions)}
                    showSearch={{ optionFilterProp: 'label' }}
                  />
                ) : (
                  <h2 className="break">{title(sub)}</h2>
                )}
                <Button type="text" danger icon={<DeleteOutlined />} onClick={() => del(sub)}>
                  删除订阅
                </Button>
              </div>
              <div className="flex wrap">
                <Badge warn={!count || !!problem}>
                  {!count ? '暂无节点' : problem ? `${problem} 个来源异常` : '正常'}
                </Badge>
                <small className="break">
                  {count} 个节点 · {sources.length} 个来源{policy && ` · ${title(policy)}`}
                </small>
              </div>
              <div className="actions subscription-actions">
                <Button type="primary" icon={<EditOutlined />} onClick={() => set(sub)}>
                  编辑配置
                </Button>
                <NodeButton item={sub} kind="subscriptions" />
                <ConfigButton sub={sub} />
                <Button href={`/subscriptions/${sub.name}?dl=1`} icon={<DownloadOutlined />}>
                  下载配置
                </Button>
              </div>
            </div>
          </Card>
          <Tabs
            key={`tabs-${sub.name}`}
            aria-label="订阅内容"
            defaultActiveKey="sources"
            destroyOnHidden
            tabBarGutter={16}
            items={[
              {
                key: 'sources',
                icon: <DatabaseOutlined />,
                label: (
                  <>
                    节点来源 <span className="chip">{sources.length}</span>
                  </>
                ),
                children: sources.length ? (
                  <SourceTable panel={panel} items={sources} compact />
                ) : (
                  <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无节点来源" />
                ),
              },
              {
                key: 'groups',
                icon: <ClusterOutlined />,
                label: '代理组',
                children: <Groups sub={sub} key={data.version} />,
              },
              {
                key: 'share',
                icon: <UploadOutlined />,
                label: (
                  <>
                    分享链接 <span className="chip">{links}</span>
                  </>
                ),
                children: (
                  <Devices panel={panel} name={sub.name} kind="subscriptions" heading="分享链接" />
                ),
              },
            ]}
          />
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
