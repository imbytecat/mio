import {
  ArrowDownOutlined,
  ArrowUpOutlined,
  DeleteOutlined,
  EditOutlined,
  HolderOutlined,
  PlusOutlined,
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
  type DragEndEvent,
} from '@dnd-kit/core'
import { Button, Empty, Input, Select, Tag } from 'antd'
import { useState, type ReactNode } from 'react'

import {
  api,
  title,
  type Change,
  type Panel,
  type Preview,
  type RouteEdit,
  type State,
} from '../api.ts'
import { ShareButton } from '../components/devices.tsx'
import { Refresh } from '../components/source-table.tsx'
import { Dialog, Submit, useAction } from '../components/ui.tsx'
import { RemoteSettings, SetName } from './sets.tsx'

type Group = State['sections'][number]
type Position = { section: string; index: number }
type Item = Position & { kind: 'group' | 'rule'; label: string }
type Drop = Position & { side: 'before' | 'after' | 'group' | 'new' }

function Handle({ item, disabled }: { item: Item; disabled: boolean }) {
  const { listeners, attributes, setNodeRef, isDragging } = useDraggable({
    id: `${item.kind}:${item.section}:${item.index}`,
    data: item,
    disabled,
  })
  return (
    <Button
      ref={(node) => setNodeRef(node)}
      type="text"
      icon={<HolderOutlined />}
      className="grip"
      {...attributes}
      {...listeners}
      disabled={disabled}
      aria-label={`拖动${item.kind === 'group' ? '分组' : '规则'} ${item.label}`}
      data-moving={isDragging || undefined}
    />
  )
}
function DropPoint({
  section,
  index,
  side,
}: {
  section: string
  index: number
  side: 'before' | 'after'
}) {
  const { setNodeRef, isOver } = useDroppable({
    id: `${section}:${index}:${side}`,
    data: { section, index, side },
  })
  return <span ref={setNodeRef} className={`drop-point ${side}${isOver ? ' over' : ''}`} />
}
function GroupTarget({ group, id, children }: { group?: Group; id: string; children: ReactNode }) {
  const { setNodeRef, isOver } = useDroppable({
    id,
    data: { section: group?.name, index: 0, side: group ? 'group' : 'new' },
  })
  return (
    <div ref={setNodeRef} className={`group-destination${isOver ? ' over' : ''}`}>
      {children}
    </div>
  )
}

function GroupDialog({
  item,
  close,
  save,
  busy,
  failure,
}: {
  item: NonNullable<Change['section']>
  close: () => void
  save: (change: Change) => void
  busy: boolean
  failure: ReactNode
}) {
  const [name, rename] = useState(item.title ?? '')
  const deleting = item.action === 'delete'
  return (
    <Dialog
      title={deleting ? '删除空分段' : item.name ? '重命名分段' : '新建分段'}
      close={close}
      locked={busy}
    >
      <form
        className="stack"
        onSubmit={(e) => {
          e.preventDefault()
          save({ section: { ...item, title: name } })
        }}
      >
        {deleting ? (
          <p>删除「{name}」？</p>
        ) : (
          <label className="field">
            分段名称
            <Input
              data-focus
              required
              disabled={busy}
              value={name}
              onChange={(e) => rename(e.target.value)}
            />
          </label>
        )}
        {failure}
        <Submit label={deleting ? '删除' : '保存'} danger={deleting} busy={busy} back={close} />
      </form>
    </Dialog>
  )
}

export function OrderBoard({
  panel,
  open,
  editSet,
  removeSet,
  personal,
}: {
  panel: Panel
  open: (r: RouteEdit) => void
  editSet: (id: string) => void
  removeSet: (item: { name: string; route?: RouteEdit }) => void
  personal: (query: string) => ReactNode
}) {
  const { data } = panel
  const groups = data.sections
  const sets = new Map(data.sets.map((set) => [set.name, set]))
  const [groupDialog, show] = useState<Change['section']>()
  const [query, search] = useState('')
  const q = query.trim().toLowerCase()
  const action = useAction()
  const [dragging, drag] = useState<Item>()
  const [filter, choose] = useState('')
  const disabled = !!q || !!filter || action.busy
  const enabled = (item?: State['sets'][number]) => {
    switch (filter) {
      case 'preset':
        return item && item.origin !== 'custom'
      case 'custom':
        return !item || item.origin === 'custom'
      case 'remote':
        return !!item?.format
      case 'local':
        return !item?.format
      case 'personal':
        return false
      default:
        return true
    }
  }
  const used = new Set(groups.flatMap((g) => (g.routes ?? []).map((r) => r.set)))
  const unused = data.sets.filter(
    (s) =>
      !used.has(s.name) &&
      enabled(s) &&
      (!q || [s.name, s.title, s.rules, s.note].some((v) => v.toLowerCase().includes(q))),
  )
  const sensors = useSensors(useSensor(PointerSensor, { activationConstraint: { distance: 5 } }))
  const save = (change: Change) =>
    void action.run(async () => {
      const preview = await api<Preview>('preview', { base: data.version, ...change })
      const version = await api<number>('apply', { key: preview.key })
      show(undefined)
      await panel.saved(change, version, preview)
    })
  function move(from: Position, destination: string, position: number) {
    if (from.section === destination && from.index === position) return
    save({
      route: { action: 'move', section: from.section, index: from.index, destination, position },
    })
  }
  function drop(event: DragEndEvent) {
    drag(undefined)
    const from = event.active.data.current as Item
    const to = event.over?.data.current as Drop | undefined
    if (!to || disabled) return
    if (from.kind === 'group') {
      if (to.side !== 'new' && from.section !== to.section)
        save({ section: { action: 'move', name: from.section, destination: to.section } })
      return
    }
    if (to.side === 'new') {
      let n = 1
      while (groups.some((g) => title(g) === `新分组 ${n}`)) n++
      save({
        route: {
          action: 'move',
          section: from.section,
          index: from.index,
          position: 0,
          newSection: `新分组 ${n}`,
        },
      })
      return
    }
    const same = from.section === to.section
    if (same && to.side === 'group') return
    const insertion = to.index + (to.side === 'after' ? 1 : 0)
    move(from, to.section, insertion - (same && insertion > from.index ? 1 : 0))
  }
  function shift(from: Position, groupIndex: number, delta: number) {
    const group = groups[groupIndex]!
    const i = from.index + delta
    if (i >= 0 && i < (group.routes?.length ?? 0)) move(from, group.name, i)
    else {
      const other = groups[groupIndex + delta]
      if (other) move(from, other.name, delta === 1 ? 0 : (other.routes?.length ?? 0))
    }
  }
  let matches = unused.length
  const includePersonal =
    !filter || filter === 'personal' || filter === 'local' || filter === 'custom'
  const personalRows = includePersonal ? personal(q) : null
  if (
    includePersonal &&
    data.overrides.some((o) => [o.host, o.target].some((v) => v.toLowerCase().includes(q)))
  )
    matches++
  return (
    <DndContext
      sensors={sensors}
      collisionDetection={pointerWithin}
      onDragStart={(e) => drag(e.active.data.current as Item)}
      onDragEnd={drop}
      onDragCancel={() => drag(undefined)}
    >
      <div className="order-workspace">
        <div className="order-tools">
          <Input
            allowClear
            prefix={<SearchOutlined />}
            aria-label="查找分流规则"
            type="search"
            value={query}
            onChange={(e) => search(e.target.value)}
            placeholder="搜索规则或出口"
          />
          <Select
            className="rule-filter"
            aria-label="筛选规则"
            value={filter}
            onChange={choose}
            options={[
              { value: '', label: '全部规则' },
              { value: 'preset', label: '预置' },
              { value: 'custom', label: '自建' },
              { value: 'personal', label: '个人' },
              { value: 'remote', label: '远程' },
              { value: 'local', label: '本地' },
              { value: 'unused', label: '未引用' },
            ]}
          />
          <GroupTarget id="new-group">
            <Button
              className="new-group"
              type="dashed"
              icon={<PlusOutlined />}
              disabled={action.busy}
              onClick={() => show({ action: 'insert' })}
            >
              {dragging?.kind === 'rule' ? '拖到新分段' : '新建分段'}
            </Button>
          </GroupTarget>
        </div>
        <div className="bar board-options">
          <small>{q || filter ? '清除筛选后可拖动' : '按顺序匹配'}</small>
          <div className="actions">
            <RemoteSettings panel={panel} />
          </div>
        </div>
        {!groupDialog && action.failure}
        <div className="order-split">
          <nav className="table group-rail" aria-label="分组导航">
            <div className="group-heading">
              分组 <small>{groups.length}</small>
            </div>
            {groups.map((g, n) => (
              <GroupTarget key={g.name} group={g} id={`group:${g.name}`}>
                <Handle
                  disabled={disabled}
                  item={{ kind: 'group', label: title(g), section: g.name, index: n }}
                />
                <Button
                  type="text"
                  className="jump"
                  onClick={() => {
                    search('')
                    choose('')
                    requestAnimationFrame(() =>
                      document
                        .getElementById(`layer-${g.name}`)
                        ?.querySelector('.layer-title')
                        ?.scrollIntoView({ block: 'start' }),
                    )
                  }}
                >
                  <span>{title(g)}</span>
                  <small>{g.routes?.length ?? 0}</small>
                </Button>
              </GroupTarget>
            ))}
          </nav>
          <div className="table order-table" aria-busy={action.busy}>
            {groups.map((sec, n) => {
              const list = sec.routes ?? []
              const rows = list.flatMap((r, i) => {
                const set = r.set ? sets.get(r.set) : undefined
                const label = set ? title(set) : (r.rule ?? '')
                if (filter === 'unused' || !enabled(set)) return []
                if (
                  q &&
                  ![label, sec.title, sec.name, r.target, set?.name, set?.rules, set?.note].some(
                    (value) => value?.toLowerCase().includes(q),
                  )
                )
                  return []
                matches++
                const from = { section: sec.name, index: i }
                const draft: RouteEdit = { ...from, ...r, action: 'replace' }
                return [
                  <div className="route-record" key={i}>
                    <DropPoint {...from} side="before" />
                    <DropPoint {...from} side="after" />
                    <div className="route-number">
                      <Handle disabled={disabled} item={{ ...from, kind: 'rule', label }} />
                      <small className="ordinal">{i + 1}</small>
                    </div>
                    {set ? (
                      <SetName panel={panel} item={set} edit={editSet} />
                    ) : (
                      <div className="route-condition">
                        <code>{r.rule}</code>
                        <Tag color="processing">单条</Tag>
                      </div>
                    )}
                    <Button
                      type="text"
                      className="route-target"
                      title="修改出口或引用"
                      icon={<EditOutlined />}
                      iconPlacement="end"
                      onClick={() => open(draft)}
                    >
                      {r.target}
                    </Button>
                    <div className="actions dense">
                      <Button
                        type="text"
                        icon={<ArrowUpOutlined />}
                        aria-label={'上移 ' + label}
                        disabled={disabled || (i === 0 && n === 0)}
                        onClick={() => shift(from, n, -1)}
                      />
                      <Button
                        type="text"
                        icon={<ArrowDownOutlined />}
                        aria-label={'下移 ' + label}
                        disabled={disabled || (i === list.length - 1 && n === groups.length - 1)}
                        onClick={() => shift(from, n, 1)}
                      />
                      {set?.format && !data.refresh.localRulesOnly && (
                        <Refresh panel={panel} name={set.name} kind="rules" />
                      )}
                      {set && (
                        <ShareButton
                          panel={panel}
                          kind="rules"
                          name={set.name}
                          label={label}
                          compact
                        />
                      )}
                      <Button
                        type="link"
                        size="small"
                        onClick={() => (set ? editSet(set.name) : open(draft))}
                      >
                        编辑
                      </Button>
                      <Button
                        type="text"
                        size="small"
                        danger
                        onClick={() =>
                          set
                            ? removeSet({ name: set.name, route: draft })
                            : open({ ...draft, action: 'delete' })
                        }
                      >
                        删除
                      </Button>
                    </div>
                  </div>,
                ]
              })
              const boundary = !sec.beforeOverrides && (n === 0 || groups[n - 1]?.beforeOverrides)
              if ((q || filter) && !rows.length)
                return boundary ? <div key="personal">{personalRows}</div> : null
              return (
                <div className="order-layer" id={`layer-${sec.name}`} key={sec.name}>
                  {boundary && personalRows}
                  <GroupTarget id={`heading:${sec.name}`} group={sec}>
                    <div className="layer-title">
                      <Handle
                        disabled={disabled}
                        item={{ kind: 'group', section: sec.name, label: title(sec), index: n }}
                      />
                      <b>{title(sec)}</b>
                      <small>{list.length}</small>
                      <Button
                        type="text"
                        size="small"
                        icon={<EditOutlined />}
                        title="重命名分组"
                        aria-label={'重命名分组 ' + title(sec)}
                        onClick={() =>
                          show({ action: 'rename', name: sec.name, title: title(sec) })
                        }
                      />
                      {!list.length && (
                        <Button
                          type="text"
                          size="small"
                          danger
                          icon={<DeleteOutlined />}
                          aria-label={'删除空分组 ' + title(sec)}
                          onClick={() =>
                            show({ action: 'delete', name: sec.name, title: title(sec) })
                          }
                        />
                      )}
                      <Button
                        type="link"
                        size="small"
                        icon={<PlusOutlined />}
                        className="push"
                        onClick={() => open({ action: 'insert', section: sec.name, index: 0 })}
                      >
                        添加规则
                      </Button>
                    </div>
                    {!list.length && <div className="blank">拖入规则</div>}
                  </GroupTarget>
                  {rows}
                </div>
              )
            })}
            {!groups.some((g) => !g.beforeOverrides) && personalRows}
            {!!unused.length && (
              <div>
                <div className="layer-title">
                  <b>未引用</b>
                  <small>{unused.length}</small>
                </div>
                {unused.map((item) => (
                  <div key={item.name} className="row wrap unused-rule">
                    <SetName panel={panel} item={item} edit={editSet} />
                    <div className="actions dense">
                      <Button
                        icon={<PlusOutlined />}
                        onClick={() =>
                          open({
                            action: 'insert',
                            section:
                              (groups.find((s) => !s.beforeOverrides) ?? groups[0])?.name ?? 'main',
                            index: 0,
                            set: item.name,
                          })
                        }
                      >
                        添加分流
                      </Button>
                      {item.format && !data.refresh.localRulesOnly && (
                        <Refresh panel={panel} kind="rules" name={item.name} />
                      )}
                      <ShareButton
                        panel={panel}
                        kind="rules"
                        name={item.name}
                        label={title(item)}
                        compact
                      />
                      <Button type="link" size="small" onClick={() => editSet(item.name)}>
                        编辑
                      </Button>
                      <Button
                        type="text"
                        size="small"
                        danger
                        onClick={() => removeSet({ name: item.name })}
                      >
                        删除
                      </Button>
                    </div>
                  </div>
                ))}
              </div>
            )}
            {(q || filter) && !matches && (q || filter !== 'personal') && (
              <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="没有匹配的规则" />
            )}
          </div>
        </div>
      </div>
      <DragOverlay dropAnimation={null}>
        {dragging ? <div className="drag-preview">{dragging.label}</div> : null}
      </DragOverlay>
      {groupDialog && (
        <GroupDialog
          item={groupDialog}
          save={save}
          busy={action.busy}
          failure={action.failure}
          close={() => {
            show(undefined)
            action.clear()
          }}
        />
      )}
    </DndContext>
  )
}
