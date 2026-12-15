import {
  ArrowRightOutlined,
  CloudServerOutlined,
  DesktopOutlined,
  GlobalOutlined,
  NodeIndexOutlined,
} from '@ant-design/icons'
import { Alert, Button, Card, Flex, Select, Tag, Typography } from 'antd'
import { Fragment, useMemo, useState } from 'react'

import type { NodeInspection } from '../api.ts'
import { destination } from '../labels.ts'
import { connectionPath, type Hop } from './dialer-path.ts'

import '../styles/connection.css'

export function PathDiagram({ hops }: { hops: Hop[] }) {
  return (
    <div className="path-diagram" role="group" aria-label="连接顺序">
      <span className="path-stop">
        <DesktopOutlined />
        本机
      </span>
      {hops.map((hop, i) => (
        <Fragment key={hop.name}>
          <ArrowRightOutlined className="path-arrow" />
          <span className={`path-stop ${hop.kind}`}>
            <small>
              {hop.kind === 'exit'
                ? '落地 · 网站看到的出口'
                : hop.kind === 'automatic'
                  ? `入口 · ${hop.mode}`
                  : i === 0
                    ? '入口'
                    : '中转'}
            </small>
            <b>{hop.name}</b>
          </span>
        </Fragment>
      ))}
      <ArrowRightOutlined className="path-arrow" />
      <span className="path-stop">
        <GlobalOutlined />
        目标网站
      </span>
    </div>
  )
}

export function ConnectionPath({
  data,
  selected,
  onSelect,
}: {
  data: NodeInspection
  selected: string
  onSelect: (name: string) => void
}) {
  const nodes = useMemo(() => new Map(data.nodes.map((n) => [n.name, n])), [data.nodes])
  const groups = useMemo(() => new Map(data.groups.map((g) => [g.name, g])), [data.groups])
  const [choices, choose] = useState(() => new Map<string, string>())
  const exit = nodes.get(selected)
  if (!exit) return null
  const path = connectionPath(exit, nodes, groups, choices)
  return (
    <Card
      size="small"
      className="connection-path"
      title={
        <Flex gap={8} align="center">
          <NodeIndexOutlined />
          连接路径<Tag>模拟</Tag>
        </Flex>
      }
      extra={
        <Button size="small" type="text" onClick={() => onSelect('')}>
          收起
        </Button>
      }
    >
      <Flex vertical gap={12}>
        <div className="path-choices">
          <div className="field">
            <span>访问网站的节点</span>
            <Select
              aria-label="访问网站的节点"
              showSearch={{ optionFilterProp: 'label' }}
              value={exit.name}
              onChange={(name) => {
                choose(new Map())
                onSelect(name)
              }}
              options={data.nodes.map((n) => ({ value: n.name, label: n.name }))}
            />
          </div>
          {path.choices.map(({ group, member }) => (
            <div key={group.name} className="field">
              <span>前置代理 · {group.name}</span>
              <Select
                aria-label={'模拟入口 ' + group.name}
                value={member}
                showSearch={{ optionFilterProp: 'label' }}
                options={[
                  ...(group.automatic ? [{ value: '', label: group.mode }] : []),
                  ...group.proxies.map((name) => ({ value: name, label: destination(name) })),
                ]}
                onChange={(name) => choose((prev) => new Map(prev).set(group.name, name))}
              />
            </div>
          ))}
        </div>
        {path.issue ? (
          <Alert type="warning" showIcon title={path.issue} />
        ) : (
          <PathDiagram hops={path.hops} />
        )}
        <Flex gap={8} align="center" wrap>
          {exit.via && <Typography.Text code>dialer-proxy: {exit.via}</Typography.Text>}
          <Typography.Text type="secondary">
            {path.issue
              ? '请检查配置中的引用。'
              : path.direct && path.hops.length === 1
                ? 'DIRECT 只跳过前置代理，仍从落地节点访问网站。'
                : path.choices.length
                  ? '只预览可选路径，实际入口由客户端决定。'
                  : '按当前配置显示。'}
          </Typography.Text>
        </Flex>
      </Flex>
    </Card>
  )
}

export function DialerGroupHint({ name, roles }: { name: string; roles: string[] }) {
  if (!roles.length) return null
  return (
    <div className="dialer-hint">
      <Flex align="center" gap={6}>
        <CloudServerOutlined />
        <Typography.Text strong>作为前置代理</Typography.Text>
      </Flex>
      <PathDiagram
        hops={[
          { kind: 'entry', name: `${name} 中的一项` },
          { kind: 'exit', name: roles.join('、') + '节点' },
        ]}
      />
    </div>
  )
}
