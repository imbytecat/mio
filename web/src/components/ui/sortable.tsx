import {
  closestCenter,
  DndContext,
  DragOverlay,
  KeyboardSensor,
  PointerSensor,
  useSensor,
  useSensors,
  type UniqueIdentifier,
} from '@dnd-kit/core'
import { restrictToParentElement, restrictToVerticalAxis } from '@dnd-kit/modifiers'
import {
  SortableContext,
  sortableKeyboardCoordinates,
  useSortable,
  verticalListSortingStrategy,
} from '@dnd-kit/sortable'
import { CSS } from '@dnd-kit/utilities'
import { GripVerticalIcon } from 'lucide-react'
import { useState, type ComponentProps, type ReactNode } from 'react'

import { cn } from '@/lib/utils'

/** Ids for rows by what they say, so that a row keeps its id when the list is reordered. */
export function uniqueIds(texts: string[]): string[] {
  const seen = new Map<string, number>()
  return texts.map((text) => {
    const n = (seen.get(text) ?? 0) + 1
    seen.set(text, n)
    return `${text}\u0000${n}`
  })
}

/** What a screen reader says of rows being moved, and how to do that with the keyboard. */
export function spoken(
  ids: string[],
  draggable: string,
): NonNullable<ComponentProps<typeof DndContext>['accessibility']> {
  const place = ({ id }: { id: UniqueIdentifier }) => ids.indexOf(String(id)) + 1
  return {
    screenReaderInstructions: { draggable },
    announcements: {
      onDragStart: ({ active }) => `已拿起第 ${place(active)} 项`,
      onDragOver: ({ over }) => (over ? `移到第 ${place(over)} 位` : undefined),
      onDragEnd: ({ over }) => (over ? `已放到第 ${place(over)} 位` : '已放回原处'),
      onDragCancel: () => '已取消，放回原处',
    },
  }
}

/** A list to reorder by dragging its rows, with the pointer or the keyboard; see useRow. */
export function SortableList({
  ids,
  onMove,
  overlay,
  children,
}: {
  /** The ids of the rows, in order. */
  ids: string[]
  onMove: (from: number, to: number) => void
  /** What follows the pointer in place of the row itself, for a list that scrolls. */
  overlay?: (at: number) => ReactNode
  children: ReactNode
}) {
  const [dragged, setDragged] = useState(-1)
  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 4 } }),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }),
  )
  return (
    <DndContext
      sensors={sensors}
      accessibility={spoken(ids, '按空格键拿起，用方向键移动，再按空格键放下，按 Esc 键取消。')}
      collisionDetection={closestCenter}
      modifiers={[restrictToVerticalAxis, ...(overlay ? [] : [restrictToParentElement])]}
      onDragStart={({ active }) => setDragged(ids.indexOf(String(active.id)))}
      onDragCancel={() => setDragged(-1)}
      onDragEnd={({ active, over }) => {
        setDragged(-1)
        const from = ids.indexOf(String(active.id))
        const to = over ? ids.indexOf(String(over.id)) : -1
        if (from >= 0 && to >= 0 && from !== to) onMove(from, to)
      }}
    >
      <SortableContext items={ids} strategy={verticalListSortingStrategy}>
        {children}
      </SortableContext>
      {overlay && (
        <DragOverlay dropAnimation={null}>{dragged >= 0 && overlay(dragged)}</DragOverlay>
      )}
    </DndContext>
  )
}

/** What makes an element a row: `row` goes on it, and `grip` on the button to drag it by. */
export type SortableRow = ReturnType<typeof useRow>

/**
 * Makes an element a row of a SortableList. A fixed one stays where it is,
 * but others can be dropped on it.
 */
export function useRow(id: string, disabled = false, fixed = false) {
  const s = useSortable({
    id,
    disabled: { draggable: disabled || fixed, droppable: disabled },
    attributes: { roleDescription: '可拖动' },
    animateLayoutChanges: () => false,
  })
  return {
    row: {
      ref: s.setNodeRef,
      style: { transform: CSS.Translate.toString(s.transform), transition: s.transition },
    },
    grip: { ref: s.setActivatorNodeRef, disabled, ...s.attributes, ...s.listeners },
    dragging: s.isDragging,
  }
}

/** What a row is dragged by. */
export function Grip({
  grip,
  label = '拖动排序',
  className,
  ...props
}: { grip: SortableRow['grip']; label?: string } & Omit<ComponentProps<'button'>, 'type'>) {
  return (
    <button
      type="button"
      {...grip}
      {...props}
      aria-label={label}
      className={cn(
        'finger flex h-7 w-5 shrink-0 cursor-grab touch-none items-center justify-center rounded text-muted-foreground/50 outline-none hover:bg-accent hover:text-muted-foreground focus-visible:ring-2 focus-visible:ring-ring/40 active:cursor-grabbing disabled:invisible',
        className,
      )}
    >
      <GripVerticalIcon className="size-3.5" />
    </button>
  )
}

/** The look of an Item while it is dragged. */
export const DRAGGED = 'relative z-10 rounded-lg bg-card shadow-lg ring-1 ring-border'
