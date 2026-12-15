import {
  ApartmentOutlined,
  CloseOutlined,
  DeploymentUnitOutlined,
  GlobalOutlined,
  HolderOutlined,
  PlusOutlined,
  RightOutlined,
  SearchOutlined,
} from '@ant-design/icons'
import {
  DndContext,
  DragOverlay,
  PointerSensor,
  pointerWithin,
  useDraggable,
  useDroppable,
  useSensor,
  useSensors,
} from '@dnd-kit/core'
import { Button, ConfigProvider, Flex, Input, Tag, Tooltip, Typography } from 'antd'
import { useState, type ReactNode } from 'react'

import { type ProxyGroup, type State } from '../api.ts'
import { destination, displayNames } from '../labels.ts'
import { groupMode } from './group-mode.tsx'
import type { ProxyNode } from './node-document.ts'

import '../styles/references.css'

type Reference = { name: string; kind: 'node' | 'group' | 'builtin'; reason?: string }

function Chip({ item, add }: { item: Reference; add: (name: string) => void }) {
  const { componentDisabled } = ConfigProvider.useConfig()
  const { attributes, listeners, setNodeRef, isDragging } = useDraggable({
    id: item.name,
    disabled: !!item.reason || !!componentDisabled,
  })
  const Icon =
    item.kind === 'group'
      ? ApartmentOutlined
      : item.kind === 'node'
        ? DeploymentUnitOutlined
        : GlobalOutlined
  return (
    <Tooltip title={item.reason ?? `点击加入或拖动 ${item.name}`}>
      <Button
        ref={(el) => setNodeRef(el)}
        icon={<Icon />}
        size="small"
        className={`ref-chip ${item.kind}`}
        data-moving={isDragging || undefined}
        {...attributes}
        {...listeners}
        disabled={!!item.reason || !!componentDisabled}
        aria-label={`引用 ${item.name}`}
        onClick={() => add(item.name)}
      >
        {destination(item.name)}
      </Button>
    </Tooltip>
  )
}

function Receiver({ children, label }: { children: ReactNode; label: string }) {
  const { isOver, setNodeRef } = useDroppable({ id: 'receive' })
  return (
    <div
      className="reference-slot"
      ref={setNodeRef}
      data-over={isOver || undefined}
      role="group"
      aria-label={label}
    >
      {children}
    </div>
  )
}

export function References({
  items,
  label,
  add,
  children,
}: {
  items: Reference[]
  label: string
  add: (name: string, index?: number) => void
  children: ReactNode
}) {
  const [query, search] = useState('')
  const [drag, setDrag] = useState('')
  const visible = items.filter((item) =>
    destination(item.name).toLowerCase().includes(query.trim().toLowerCase()),
  )
  const sensors = useSensors(useSensor(PointerSensor, { activationConstraint: { distance: 5 } }))
  return (
    <DndContext
      sensors={sensors}
      collisionDetection={pointerWithin}
      onDragStart={({ active }) => setDrag(String(active.id))}
      onDragCancel={() => setDrag('')}
      onDragEnd={({ active, over }) => {
        setDrag('')
        if (over) add(String(active.id))
      }}
    >
      <div className="ref-workspace">
        <div className="reference-shelf">
          {items.length > 6 && (
            <Input
              allowClear
              prefix={<SearchOutlined />}
              aria-label="搜索可用引用"
              size="small"
              placeholder="搜索名称"
              value={query}
              onChange={(e) => search(e.target.value)}
              onPressEnter={(e) => {
                e.preventDefault()
                if (visible.length === 1 && !visible[0]?.reason && visible[0]) add(visible[0].name)
              }}
            />
          )}
          <Flex wrap gap={6} className="ref-list">
            {visible.length ? (
              visible.map((item) => <Chip key={item.name} item={item} add={add} />)
            ) : (
              <Typography.Text type="secondary">没有匹配的引用</Typography.Text>
            )}
          </Flex>
        </div>
        <Receiver label={label}>{children}</Receiver>
      </div>
      <DragOverlay dropAnimation={null}>
        {drag && (
          <Tag color="cyan" className="ref-overlay">
            <HolderOutlined />
            {destination(drag)}
          </Tag>
        )}
      </DragOverlay>
    </DndContext>
  )
}

export function groupReferences(
  groups: ProxyGroup[],
  targets: string[],
  owner: string,
  used: (string | null)[],
): Reference[] {
  const parents = new Map<string, string[]>()
  for (const g of groups)
    for (const child of [...(g.prepend ?? []), ...(g.append ?? [])]) {
      const list = parents.get(child) ?? []
      list.push(g.name)
      parents.set(child, list)
    }
  const blocked = new Map([[owner, owner]])
  for (const [child, path] of blocked)
    for (const parent of parents.get(child) ?? []) {
      if (!blocked.has(parent)) blocked.set(parent, `${parent} → ${path}`)
    }
  const names = new Set(groups.map((g) => g.name))
  return targets
    .filter((t) => !used.includes(t) && t !== owner)
    .map((name) => ({
      name,
      kind: names.has(name) ? 'group' : 'builtin',
      ...(blocked.has(name) ? { reason: `循环引用：${owner} → ${blocked.get(name)}` } : {}),
    }))
}

export function GroupReference({
  data,
  name,
  trail = [],
}: {
  data: State
  name: string
  trail?: string[]
}) {
  const [open, toggle] = useState(false)
  const group = data.groups.find((item) => item.name === name)
  if (!group) return <span className="break">{destination(name)}</span>
  if (trail.includes(name)) return <Tag color="error">循环 · {name}</Tag>
  const next = [...trail, name]
  const mode = groupMode(data.groupTypes, group)
  const names = open && group.sources?.length ? displayNames(data.sources) : undefined
  const nodeSource = group.sources?.length
    ? group.sources.map((k) => names?.get(k) ?? k).join('、')
    : group.pool
      ? data.pools.find((p) => p.name === group.pool)?.note || group.pool
      : ''
  const members = [...(group.prepend ?? []), ...(nodeSource ? [null] : []), ...(group.append ?? [])]
  return (
    <div className="ref-branch">
      <Button
        size="small"
        type="text"
        aria-expanded={open}
        aria-label={`${open ? '收起' : '展开'}代理组 ${name}`}
        onClick={() => toggle(!open)}
        icon={<RightOutlined rotate={open ? 90 : 0} />}
      >
        <ApartmentOutlined />
        {name}
      </Button>
      {open && (
        <div className="ref-children">
          <Typography.Text type="secondary">{mode.label}</Typography.Text>
          {members.length ? (
            members.map((member, i) =>
              member === null ? (
                <div className="break" key={i}>
                  <DeploymentUnitOutlined /> {nodeSource}
                </div>
              ) : (
                <GroupReference data={data} key={i} name={member} trail={next} />
              ),
            )
          ) : (
            <div>直连 · DIRECT</div>
          )}
        </div>
      )}
    </div>
  )
}

export function DialerSlot({
  nodes,
  index,
  data,
  inherited,
  assign,
}: {
  nodes: ProxyNode[]
  index: number
  data: State
  inherited: string
  assign: (v: string | undefined) => void
}) {
  const [open, toggle] = useState(false)
  const current = nodes[index]
  if (!current) return null
  const value = inherited || current['dialer-proxy']
  const local = new Map(nodes.filter((n) => n.name).map((n) => [String(n.name), n]))
  const items: Reference[] = []
  if (open) {
    for (const [name, node] of local) {
      if (node === current) continue
      const seen = new Set([current])
      let link: ProxyNode | undefined = node
      while (link && !seen.has(link)) {
        seen.add(link)
        link = local.get(link['dialer-proxy'] ?? '')
      }
      items.push({
        name,
        kind: 'node',
        ...(link ? { reason: '此节点已引用当前节点，不能形成循环' } : {}),
      })
    }
    for (const g of data.groups) if (!local.has(g.name)) items.push({ name: g.name, kind: 'group' })
    items.push({ name: 'DIRECT', kind: 'builtin' })
  }
  return (
    <div className="dialer-field">
      <Flex align="center" justify="space-between" gap={6} wrap>
        <Typography.Text strong>前置代理</Typography.Text>
        {inherited ? (
          <Tag>由角色指定 · {inherited}</Tag>
        ) : (
          <Button size="small" type="link" aria-expanded={open} onClick={() => toggle(!open)}>
            {open ? '收起' : value ? `更换 · ${value}` : '添加前置代理'}
          </Button>
        )}
      </Flex>
      {open && !inherited && (
        <References items={items} label="前置代理槽位" add={(name) => assign(name)}>
          {value ? (
            <Flex align="center" justify="space-between" gap={8}>
              <b className="break">{value}</b>
              <Button
                type="text"
                size="small"
                icon={<CloseOutlined />}
                aria-label="移除前置代理"
                onClick={() => assign(undefined)}
              />
            </Flex>
          ) : (
            <span className="ref-empty">
              <PlusOutlined /> 拖到这里，或点击上方代理
            </span>
          )}
        </References>
      )}
      {value && (
        <div className="dialer-inline break">
          本机 → {value === 'DIRECT' ? '' : `${value} → `}
          {String(current.name || '当前节点')} → 目标网站
        </div>
      )}
    </div>
  )
}
