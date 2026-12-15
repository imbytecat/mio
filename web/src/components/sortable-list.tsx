import { HolderOutlined } from '@ant-design/icons'
import {
  DndContext,
  DragOverlay,
  KeyboardSensor,
  PointerSensor,
  closestCenter,
  pointerWithin,
  useSensor,
  useSensors,
} from '@dnd-kit/core'
import {
  SortableContext,
  sortableKeyboardCoordinates,
  useSortable,
  verticalListSortingStrategy,
} from '@dnd-kit/sortable'
import { Button } from 'antd'
import { useState, type ReactNode } from 'react'

import '../styles/sortable.css'

type Row = { id: string; label: string; fixed?: boolean; heading?: boolean; content: ReactNode }

function SortRow({ row }: { row: Row }) {
  const {
    attributes,
    listeners,
    setNodeRef,
    setActivatorNodeRef,
    isDragging,
    isOver,
    index,
    activeIndex,
  } = useSortable({
    id: row.id,
    disabled: { draggable: !!row.fixed, droppable: false },
  })
  const drop =
    isOver && !isDragging ? (row.heading || index > activeIndex ? 'after' : 'before') : undefined
  return (
    <div
      ref={setNodeRef}
      className="sort-row"
      data-insert={drop}
      data-dragging={isDragging || undefined}
      data-heading={row.heading || undefined}
    >
      {!row.fixed && (
        <Button
          className="sort-handle"
          type="text"
          size="small"
          ref={(element) => setActivatorNodeRef(element)}
          {...attributes}
          {...listeners}
          aria-label={'拖动 ' + row.label}
          title="拖动排序"
          icon={<HolderOutlined />}
        />
      )}
      {row.content}
    </div>
  )
}

export function SortableList({
  rows,
  move,
  label,
}: {
  rows: Row[]
  move: (from: number, to: number) => void
  label: string
}) {
  const [active, setActive] = useState('')
  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 4 } }),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }),
  )
  return (
    <DndContext
      sensors={sensors}
      collisionDetection={(args) =>
        args.pointerCoordinates ? pointerWithin(args) : closestCenter(args)
      }
      accessibility={{
        screenReaderInstructions: {
          draggable: '按空格选择，按方向键移动，再按空格放下。按 Esc 取消。',
        },
      }}
      onDragStart={(event) => setActive(String(event.active.id))}
      onDragCancel={() => setActive('')}
      onDragEnd={({ active, over }) => {
        setActive('')
        if (!over || active.id === over.id) return
        const from = rows.findIndex((row) => row.id === active.id)
        const to = rows.findIndex((row) => row.id === over.id)
        if (from !== -1 && to !== -1) move(from, to)
      }}
    >
      <SortableContext items={rows} strategy={verticalListSortingStrategy}>
        <div role="group" aria-label={label} className="sort-list">
          {rows.map((row) => (
            <SortRow row={row} key={row.id} />
          ))}
        </div>
      </SortableContext>
      <DragOverlay dropAnimation={null}>
        {active && <div className="sort-ghost">{rows.find((r) => r.id === active)?.label}</div>}
      </DragOverlay>
    </DndContext>
  )
}
