import {
  ArrowDownOutlined,
  ArrowUpOutlined,
  VerticalAlignBottomOutlined,
  VerticalAlignTopOutlined,
} from '@ant-design/icons'
import { Button, Flex, Tag, Typography } from 'antd'
import { useLayoutEffect, useRef } from 'react'

import { title, type RouteEdit, type State } from '../api.ts'
import { SortableList } from '../components/sortable-list.tsx'

export type Placement = { section: string; index: number }

type Slot = Placement & { id: string; label: string; target?: string; heading?: boolean }

// Positions refer to the destination list after removing the original rule.
export function RulePlacement({
  data,
  initial,
  position,
  move,
  label,
  target,
}: {
  data: State
  initial?: RouteEdit
  position: Placement
  move: (p: Placement) => void
  label: string
  target: string
}) {
  const list = useRef<HTMLDivElement>(null)
  const names = new Map(data.sets.map((set) => [set.name, title(set)]))
  const groups = data.sections.length
    ? data.sections
    : [{ name: 'main', title: '默认分流', routes: [] }]
  const slots: Slot[] = []
  let last = 0
  for (const group of groups) {
    const section = group.name
    const existing = (group.routes ?? []).filter(
      (_, index) =>
        initial?.action !== 'replace' || section !== initial.section || index !== initial.index,
    )
    slots.push({ id: `group:${section}`, heading: true, label: title(group), section, index: 0 })
    const members: Slot[] = existing.map((route, index) => ({
      id: `rule:${section}:${index}`,
      section,
      index,
      target: route.target,
      label: route.set ? (names.get(route.set) ?? route.set) : (route.rule ?? ''),
    }))
    if (section === position.section) {
      last = members.length
      members.splice(position.index, 0, { ...position, id: 'draft', label, target })
    }
    slots.push(...members)
  }
  const current = slots.findIndex((slot) => slot.id === 'draft')
  function place(at: number) {
    const slot = slots[at]
    if (!slot || at === current) return
    const index = slot.heading ? 0 : slot.index + (at > current ? 1 : 0)
    move({ section: slot.section, index })
  }
  useLayoutEffect(() => {
    const container = list.current
    const row = container?.querySelector<HTMLElement>('.sort-row:has(.current-rule)')
    if (container && row)
      container.scrollTop = row.offsetTop - (container.clientHeight - row.offsetHeight) / 2
  }, [position.section, position.index])
  const rows = slots.map((slot, i) => {
    const draft = i === current
    const content = slot.heading ? (
      <Button type="text" block className="slot-group" onClick={() => place(i)}>
        {slot.label}
      </Button>
    ) : draft ? (
      <Flex align="center" gap={6} className="current-rule grow">
        <Tag color="processing">当前</Tag>
        <Typography.Text ellipsis={{ tooltip: label }} className="grow" strong>
          {label}
        </Typography.Text>
        <Typography.Text ellipsis className="slot-target">
          {target}
        </Typography.Text>
        <Button
          type="text"
          size="small"
          icon={<ArrowUpOutlined />}
          aria-label="当前规则上移"
          disabled={position.index === 0}
          onClick={() => move({ ...position, index: position.index - 1 })}
        />
        <Button
          type="text"
          size="small"
          icon={<ArrowDownOutlined />}
          aria-label="当前规则下移"
          disabled={position.index === last}
          onClick={() => move({ ...position, index: position.index + 1 })}
        />
      </Flex>
    ) : (
      <Button type="text" block className="slot-rule" title={slot.label} onClick={() => place(i)}>
        <span>{slot.label}</span>
        <small>{slot.target}</small>
      </Button>
    )
    return { id: slot.id, label: slot.label, fixed: !draft, heading: !!slot.heading, content }
  })
  return (
    <div className="placement">
      <Flex justify="space-between" align="center" gap={8}>
        <Typography.Text strong>匹配顺序</Typography.Text>
        <Flex gap={4}>
          <Button
            icon={<VerticalAlignTopOutlined />}
            type="text"
            size="small"
            disabled={position.index === 0}
            onClick={() => move({ ...position, index: 0 })}
          >
            组首
          </Button>
          <Button
            icon={<VerticalAlignBottomOutlined />}
            type="text"
            size="small"
            disabled={position.index === last}
            onClick={() => move({ ...position, index: last })}
          >
            组末
          </Button>
        </Flex>
      </Flex>
      <div ref={list} className="placement-scroll">
        <SortableList rows={rows} label="拖动当前规则调整顺序" move={(_, to) => place(to)} />
      </div>
    </div>
  )
}
