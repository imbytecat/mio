import {
  closestCenter,
  DndContext,
  DragOverlay,
  KeyboardSensor,
  PointerSensor,
  useSensor,
  useSensors,
} from '@dnd-kit/core'
import { restrictToParentElement, restrictToVerticalAxis } from '@dnd-kit/modifiers'
import {
  SortableContext,
  sortableKeyboardCoordinates,
  useSortable,
  verticalListSortingStrategy,
} from '@dnd-kit/sortable'
import { CSS } from '@dnd-kit/utilities'
import { useState, type ReactNode } from 'react'

/** Ids for rows by what they say, so that a row keeps its id when the list is reordered. */
export function uniqueIds(texts: string[]): string[] {
  const seen = new Map<string, number>()
  return texts.map((text) => {
    const n = (seen.get(text) ?? 0) + 1
    seen.set(text, n)
    return `${text}\u0000${n}`
  })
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
