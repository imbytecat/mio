import {
  closestCenter,
  DndContext,
  DragOverlay,
  MeasuringStrategy,
  PointerSensor,
  useSensor,
  useSensors,
  type DragEndEvent,
  type DragStartEvent,
} from '@dnd-kit/core'
import { restrictToVerticalAxis } from '@dnd-kit/modifiers'
import {
  arrayMove,
  SortableContext,
  useSortable,
  verticalListSortingStrategy,
} from '@dnd-kit/sortable'
import { CSS } from '@dnd-kit/utilities'
import { useQuery } from '@tanstack/react-query'
import { defaultRangeExtractor, useVirtualizer, type Range } from '@tanstack/react-virtual'
import { ListPlusIcon, SearchXIcon } from 'lucide-react'
import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
  type ReactNode,
} from 'react'
import { toast } from 'sonner'
import { create } from 'zustand'
import { persist } from 'zustand/middleware'

import { OutboundPicker } from '@/components/outbound-picker'
import { RuleSetSheet, type RuleSetTarget } from '@/components/rulesets/sheet'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { Empty } from '@/components/ui/misc'
import { api } from '@/lib/api'
import { useIntentOf } from '@/lib/intent'
import { headerTitle, ruleType, sections, splitRule, withTarget, type RuleRow } from '@/lib/rules'
import { setsByName } from '@/lib/rulesets'
import type { Diagnostic, RuleSet } from '@/lib/types'
import { isMac } from '@/lib/utils'
import { BUILTINS, outboundNames, uniqueName } from '@/lib/yaml'
import { undo, useDiagnostics, useDoc, useEditor, useOutboundNames } from '@/store/editor'

import { SectionAdd } from './add-rule'
import { geoHint } from './condition'
import { isMatch, mutateRows, rowsNow } from './rows'
import { RuleDialog, type EditedRule } from './rule-dialog'
import {
  DragPreview,
  HeaderLine,
  RuleLine,
  type DragProps,
  type RuleActions,
  type TargetKind,
} from './rule-row'

// ---------------------------------------------------------------------------
// What is shown

interface Item {
  row: RuleRow
  /** Position in rows. */
  pos: number
  /** The header the row is under. */
  section: string | null
}

/** Whether a rule is what the filter looks for: by what it says, or the set it uses. */
function matches(row: RuleRow, q: string, sets: Map<string, RuleSet>): boolean {
  if (row.kind !== 'rule') return false
  const parts = splitRule(row.raw)
  const set = parts.type === 'RULE-SET' ? sets.get(parts.payload) : undefined
  return [
    row.raw,
    row.note,
    ruleType(parts.type)?.label ?? '',
    set?.name ?? '',
    set?.note ?? '',
    geoHint(parts.type, parts.payload) ?? '',
  ].some((t) => t.toLowerCase().includes(q))
}

function visibleItems(
  rows: RuleRow[],
  collapsed: ReadonlySet<string>,
  filter: string,
  collapseAll: boolean,
  sets: Map<string, RuleSet>,
): Item[] {
  const out: Item[] = []
  let section: string | null = null
  if (filter) {
    const q = filter.toLowerCase()
    let header: Item | null = null
    rows.forEach((row, pos) => {
      if (row.kind === 'header') {
        section = row.id
        header = { row, pos, section }
        return
      }
      if (!matches(row, q, sets)) return
      if (header) out.push(header)
      header = null
      out.push({ row, pos, section })
    })
    return out
  }
  rows.forEach((row, pos) => {
    if (row.kind === 'header') {
      section = row.id
      out.push({ row, pos, section })
    } else if (!section || !(collapseAll || collapsed.has(section))) {
      out.push({ row, pos, section })
    }
  })
  return out
}

/**
 * The full row order after moving one visible item. Rules hidden in collapsed
 * sections travel with their header; a rule dropped right below a collapsed
 * header from above becomes the first rule of that section.
 */
function reorder(rows: RuleRow[], items: Item[], from: number, to: number): string[] {
  const visible = new Set(items.map((it) => it.row.id))
  const hidden = new Map<string, string[]>()
  let section: string | null = null
  for (const row of rows) {
    if (row.kind === 'header') section = row.id
    else if (!visible.has(row.id) && section)
      hidden.set(section, [...(hidden.get(section) ?? []), row.id])
  }
  const moved = items[from]!.row
  const order = arrayMove(
    items.map((it) => it.row.id),
    from,
    to,
  )
  const out: string[] = []
  for (let i = 0; i < order.length; i++) {
    const id = order[i]!
    out.push(id)
    const rest = hidden.get(id)
    if (!rest) continue
    // Moving down past a folded header lands at the top of its section; moving up, at the end.
    if (moved.kind === 'rule' && from < to && order[i + 1] === moved.id) {
      out.push(moved.id)
      i++
    }
    out.push(...rest)
  }
  return out
}

// ---------------------------------------------------------------------------

function Sortable({
  id,
  disabled,
  children,
}: {
  id: string
  disabled: boolean
  children: (drag: DragProps) => ReactNode
}) {
  const s = useSortable({ id, disabled, animateLayoutChanges: () => false })
  return children({
    attributes: s.attributes,
    listeners: s.listeners,
    setActivatorNodeRef: s.setActivatorNodeRef,
    setNodeRef: s.setNodeRef,
    style: { transform: CSS.Translate.toString(s.transform), transition: s.transition },
    dragging: s.isDragging,
  })
}

const EMPTY_DIAGNOSTICS: Diagnostic[] = []

/** Folded sections per profile, by header id, kept across visits. */
const useFolds = create<{ folds: Record<string, string[]> }>()(
  persist(() => ({ folds: {} }), { name: 'mio-folds' }),
)

export function setFolds(profileId: string, ids: string[]) {
  useFolds.setState((s) => ({ folds: { ...s.folds, [profileId]: ids } }))
}

const NO_FOLDS: string[] = []

export function RuleList({
  rows,
  filter,
  reveal,
  onRevealed,
  readOnly,
}: {
  rows: RuleRow[]
  filter: string
  /** A rule index (in the YAML list) to scroll to and highlight. */
  reveal: number | null
  onRevealed: () => void
  readOnly: boolean
}) {
  const profileId = useEditor((s) => s.profileId)
  const ruleSets = useEditor((s) => s.inspection?.ruleSets)
  const diagnostics = useDiagnostics()
  const doc = useDoc()
  const library = useQuery({ queryKey: ['rulesets'], queryFn: api.ruleSets })
  const sets = useMemo(() => setsByName(doc, library.data), [doc, library.data])

  const folds = useFolds((s) => (profileId ? s.folds[profileId] : undefined) ?? NO_FOLDS)
  const collapsed = useMemo(() => new Set(folds), [folds])
  const setCollapsed = useCallback(
    (fn: (c: Set<string>) => Set<string>) => {
      if (!profileId) return
      const headers = new Set(rowsNow().flatMap((r) => (r.kind === 'header' ? [r.id] : [])))
      const current = new Set(useFolds.getState().folds[profileId] ?? [])
      setFolds(
        profileId,
        [...fn(current)].filter((id) => headers.has(id)),
      )
    },
    [profileId],
  )
  const [selected, setSelected] = useState<string | null>(null)
  /** The header whose title is being edited. */
  const [editing, setEditing] = useState<string | null>(null)
  const [dialog, setDialog] = useState<EditedRule | null>(null)
  const [sheet, setSheet] = useState<RuleSetTarget | null>(null)
  const [flash, setFlash] = useState<string | null>(null)
  const [active, setActive] = useState<RuleRow | null>(null)
  const [pendingScroll, setPendingScroll] = useState<string | null>(null)

  const collapseAll = active?.kind === 'header'
  const items = useMemo(
    () => visibleItems(rows, collapsed, filter, collapseAll, sets),
    [rows, collapsed, filter, collapseAll, sets],
  )
  const ids = useMemo(() => items.map((it) => it.row.id), [items])
  const draggable = !filter && !readOnly

  // Lookups for rendering.
  const counts = useMemo(() => new Map(sections(rows).map((s) => [s.id, s])), [rows])
  const titles = useMemo(() => {
    const m = new Map<string, string>()
    for (const r of rows) if (r.kind === 'header') m.set(r.id, headerTitle(r.text))
    return m
  }, [rows])
  const problems = useMemo(() => {
    const m = new Map<number, Diagnostic[]>()
    for (const d of diagnostics) {
      const [key, index] = d.path
      if (key === 'rules' && typeof index === 'number') m.set(index, [...(m.get(index) ?? []), d])
    }
    return m
  }, [diagnostics])
  const outbounds = useOutboundNames()
  const targetKind = useMemo(() => {
    const g = new Set(outbounds.groups)
    const p = new Set(outbounds.proxies)
    return (target: string): TargetKind => {
      if (target === 'DIRECT') return 'direct'
      if (target === 'REJECT' || target === 'REJECT-DROP') return 'reject'
      if ((BUILTINS as readonly string[]).includes(target)) return 'pass'
      if (g.has(target)) return 'group'
      if (p.has(target)) return 'proxy'
      return 'missing'
    }
  }, [outbounds])
  const firstMatch = useMemo(() => rows.findIndex(isMatch), [rows])

  // Latest values for the stable action callbacks.
  const state = useRef({ rows, items, collapsed })
  state.current = { rows, items, collapsed }

  // -------------------------------------------------------------------------
  // Virtual list with a sticky section header

  const scrollRef = useRef<HTMLDivElement>(null)
  const headerIndexes = useMemo(
    () => items.flatMap((it, i) => (it.row.kind === 'header' ? [i] : [])),
    [items],
  )
  const stickyRef = useRef(-1)
  const activeIndex = active ? ids.indexOf(active.id) : -1
  const rangeExtractor = useCallback(
    (range: Range) => {
      let sticky = -1
      for (const i of headerIndexes) {
        if (i <= range.startIndex) sticky = i
        else break
      }
      stickyRef.current = sticky
      const next = new Set(defaultRangeExtractor(range))
      if (sticky >= 0) next.add(sticky)
      if (activeIndex >= 0) next.add(activeIndex)
      return [...next].sort((a, b) => a - b)
    },
    [headerIndexes, activeIndex],
  )
  const virtualizer = useVirtualizer({
    count: items.length,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => 36,
    overscan: 12,
    getItemKey: (i) => ids[i] ?? i,
    rangeExtractor,
  })

  const scrollTo = useCallback(
    (id: string, align: 'auto' | 'center' = 'auto') => {
      const i = state.current.items.findIndex((it) => it.row.id === id)
      if (i >= 0) virtualizer.scrollToIndex(i, { align })
    },
    [virtualizer],
  )

  useEffect(() => {
    if (!pendingScroll) return
    if (items.some((it) => it.row.id === pendingScroll)) {
      scrollTo(pendingScroll, 'center')
      setPendingScroll(null)
    }
  }, [items, pendingScroll, scrollTo])

  // Reveal a rule asked for by the tester or a diagnostic.
  useEffect(() => {
    if (reveal === null) return
    onRevealed()
    let section: string | null = null
    let target: RuleRow | null = null
    for (const row of rows) {
      if (row.kind === 'header') section = row.id
      else if (row.index === reveal) {
        target = row
        break
      }
    }
    if (!target) return
    if (section && collapsed.has(section)) {
      const s = section
      setCollapsed((c) => new Set([...c].filter((x) => x !== s)))
    }
    setSelected(target.id)
    setFlash(target.id)
    setPendingScroll(target.id)
  }, [reveal, rows, collapsed, onRevealed, setCollapsed])

  useEffect(() => {
    if (!flash) return
    const t = setTimeout(() => setFlash(null), 1600)
    return () => clearTimeout(t)
  }, [flash])

  // -------------------------------------------------------------------------
  // Actions

  const select = useCallback((id: string | undefined) => {
    if (!id) return
    setSelected(id)
    setEditing((e) => (e === id ? e : null))
  }, [])

  const focusList = () => scrollRef.current?.focus({ preventScroll: true })

  const actions: RuleActions = useMemo(() => {
    const find = (id: string) => state.current.rows.findIndex((r) => r.id === id)
    const ruleAt = (rows: RuleRow[], id: string) => {
      const i = rows.findIndex((r) => r.id === id)
      const row = rows[i]
      return row?.kind === 'rule' ? { i, row } : null
    }
    return {
      select,
      startEdit: (id) => {
        if (readOnly) return
        const row = state.current.rows[find(id)]
        if (!row) return
        setSelected(id)
        if (row.kind === 'header') setEditing(id)
        else setDialog({ id, raw: row.raw, note: row.note })
      },
      cancelEdit: () => {
        setEditing(null)
        focusList()
      },
      editSet: (set) => setSheet({ set }),
      remove: (id) => {
        const current = state.current.rows[find(id)]
        if (!current) return
        const label =
          current.kind === 'header'
            ? `删除分组标题「${headerTitle(current.text)}」`
            : `删除规则 ${current.raw}`
        const res = mutateRows(label, (rows) => {
          const i = rows.findIndex((r) => r.id === id)
          if (i < 0) return
          rows.splice(i, 1)
          return Math.min(i, rows.length - 1)
        })
        if (!res.ok) return
        select(res.id)
        focusList()
        toast(current.kind === 'header' ? '已删除分组标题，规则都还在' : '已删除规则', {
          action: { label: '撤销', onClick: () => undo() },
        })
      },
      duplicate: (id) => {
        const res = mutateRows('复制规则', (rows) => {
          const hit = ruleAt(rows, id)
          if (!hit || isMatch(hit.row)) return
          rows.splice(hit.i + 1, 0, {
            ...hit.row,
            id: 'copy',
            index: -1,
            node: null,
            blank: false,
            lines: [],
          })
          return hit.i + 1
        })
        select(res.id)
      },
      toggle: (id) => {
        const current = state.current.rows[find(id)]
        if (!current || current.kind !== 'rule') return
        const res = mutateRows(
          `${current.disabled ? '启用' : '停用'}规则 ${current.raw}`,
          (rows) => {
            const hit = ruleAt(rows, id)
            if (!hit) return
            rows[hit.i] = { ...hit.row, disabled: !hit.row.disabled, node: null, lines: [] }
            return hit.i
          },
        )
        select(res.id)
      },
      retarget: (id, target) => {
        const res = mutateRows(`规则改走 ${target}`, (rows) => {
          const hit = ruleAt(rows, id)
          if (!hit) return
          rows[hit.i] = { ...hit.row, raw: withTarget(hit.row.raw, target) }
          return hit.i
        })
        select(res.id)
      },
      moveTop: (id) => {
        const res = mutateRows('移到最前面', (rows) => {
          const i = rows.findIndex((r) => r.id === id)
          if (i <= 0 || isMatch(rows[i]!)) return
          const [row] = rows.splice(i, 1)
          const next = rows[0]
          if (next?.kind === 'header') rows[0] = { ...next, blank: true }
          rows.unshift({ ...row!, blank: false })
          return 0
        })
        select(res.id)
        if (res.id) setPendingScroll(res.id)
      },
      moveEnd: (id) => {
        const res = mutateRows('移到最后', (rows) => {
          const i = rows.findIndex((r) => r.id === id)
          if (i < 0 || isMatch(rows[i]!)) return
          const [row] = rows.splice(i, 1)
          const match = rows.findIndex(isMatch)
          const at = match < 0 ? rows.length : match
          rows.splice(at, 0, { ...row!, blank: false })
          return at
        })
        select(res.id)
        if (res.id) setPendingScroll(res.id)
      },
      insertHeader: (id) => {
        const taken = state.current.rows.flatMap((r) => (r.kind === 'header' ? [r.text] : []))
        const text = uniqueName('新分组', taken)
        const res = mutateRows(`插入分组标题「${text}」`, (rows) => {
          const i = rows.findIndex((r) => r.id === id)
          if (i < 0) return
          rows.splice(i, 0, { kind: 'header', id: 'new', text, blank: i > 0 })
          return i
        })
        if (res.id) {
          setSelected(res.id)
          setEditing(res.id)
        }
      },
    }
  }, [readOnly, select])

  useIntentOf('new-section', () => {
    if (readOnly) return
    const taken = rowsNow().flatMap((r) => (r.kind === 'header' ? [r.text] : []))
    const text = uniqueName('新分组', taken)
    const res = mutateRows(`新建分组「${text}」`, (rows) => {
      rows.unshift({ kind: 'header', id: 'new', text })
      return 0
    })
    if (!res.id) return
    setSelected(res.id)
    setEditing(res.id)
    setPendingScroll(res.id)
  })

  const toggleSection = useCallback(
    (id: string) => {
      setCollapsed((c) => {
        const next = new Set(c)
        if (!next.delete(id)) next.add(id)
        return next
      })
    },
    [setCollapsed],
  )

  const commitHeader = useCallback(
    (id: string, title: string) => {
      const res = mutateRows(`重命名分组「${title}」`, (rows) => {
        const i = rows.findIndex((r) => r.id === id)
        const row = rows[i]
        if (!row || row.kind !== 'header') return
        const rest = row.text.split('\n').slice(1)
        rows[i] = { ...row, text: [title.trim(), ...rest].join('\n') }
        return i
      })
      // Keep the section folded as it was under its new name.
      if (res.id && collapsed.has(id))
        setCollapsed((c) => new Set([...c].filter((x) => x !== id)).add(res.id!))
      setEditing(null)
      select(res.id)
      focusList()
    },
    [collapsed, select, setCollapsed],
  )

  /** Moves a visible item, as dragging does. */
  const moveVisible = useCallback(
    (from: number, to: number, list: Item[]) => {
      const { rows } = state.current
      const moved = list[from]?.row
      // Nothing goes below the final MATCH, which stays where it is.
      const match = list.findIndex((it) => isMatch(it.row))
      if (match >= 0 && from < match && to >= match) to = match - 1
      if (!moved || isMatch(moved) || from === to || to < 0 || to >= list.length) return
      const order = reorder(rows, list, from, to)
      if (order.length !== rows.length) return
      const res = mutateRows(
        moved.kind === 'header'
          ? `移动分组「${headerTitle(moved.text)}」`
          : `移动规则 ${moved.raw}`,
        (current) => {
          const byId = new Map(current.map((r) => [r.id, r]))
          const next = order.map((id) => byId.get(id))
          if (next.some((r) => !r) || next.length !== current.length) return
          current.splice(0, current.length, ...(next as RuleRow[]))
          return order.indexOf(moved.id)
        },
      )
      if (!res.id) return
      select(res.id)
      setPendingScroll(res.id)
      // Open the section a rule landed in.
      if (moved.kind === 'rule') {
        let section: string | null = null
        for (const row of rowsNow()) {
          if (row.kind === 'header') section = row.id
          if (row.id === res.id) break
        }
        if (section && state.current.collapsed.has(section)) {
          const s = section
          setCollapsed((c) => new Set([...c].filter((x) => x !== s)))
        }
      }
    },
    [select, setCollapsed],
  )

  // -------------------------------------------------------------------------
  // Drag and drop

  const sensors = useSensors(useSensor(PointerSensor, { activationConstraint: { distance: 4 } }))

  const onDragStart = (e: DragStartEvent) => {
    const row = rows.find((r) => r.id === e.active.id)
    setActive(row ?? null)
    setEditing(null)
  }

  const onDragEnd = (e: DragEndEvent) => {
    const list = items
    setActive(null)
    if (!e.over || e.active.id === e.over.id) return
    const from = list.findIndex((it) => it.row.id === e.active.id)
    const to = list.findIndex((it) => it.row.id === e.over!.id)
    if (from >= 0 && to >= 0) moveVisible(from, to, list)
  }

  // -------------------------------------------------------------------------
  // Keyboard

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    // Only for the list itself, not for popovers rendered from its rows.
    if (!e.currentTarget.contains(e.target as Node) || e.defaultPrevented) return
    const target = e.target as HTMLElement
    if (target.closest('input, textarea, [contenteditable="true"]')) return
    if (target !== e.currentTarget && (e.key === 'Enter' || e.key === ' ')) return
    const mod = isMac ? e.metaKey : e.ctrlKey
    const at = selected ? items.findIndex((it) => it.row.id === selected) : -1
    const current = at >= 0 ? items[at]!.row : null
    const go = (i: number) => {
      const it = items[Math.max(0, Math.min(items.length - 1, i))]
      if (!it) return
      select(it.row.id)
      scrollTo(it.row.id)
      focusList()
    }
    const handled = () => {
      e.preventDefault()
      e.stopPropagation()
    }
    if (e.key === 'ArrowDown' && e.altKey && current?.kind === 'rule' && draggable) {
      handled()
      moveVisible(at, at + 1, items)
    } else if (e.key === 'ArrowUp' && e.altKey && current?.kind === 'rule' && draggable) {
      handled()
      moveVisible(at, at - 1, items)
    } else if (e.key === 'ArrowDown' && !e.altKey && !mod) {
      handled()
      go(at + 1)
    } else if (e.key === 'ArrowUp' && !e.altKey && !mod) {
      handled()
      go(at < 0 ? items.length - 1 : at - 1)
    } else if (e.key === 'Home') {
      handled()
      go(0)
    } else if (e.key === 'End') {
      handled()
      go(items.length - 1)
    } else if (!current || readOnly) {
      return
    } else if (e.key === 'Enter') {
      handled()
      actions.startEdit(current.id)
    } else if (e.key === 'Delete' || (e.key === 'Backspace' && mod)) {
      handled()
      actions.remove(current.id)
    } else if (mod && e.key.toLowerCase() === 'd' && current.kind === 'rule') {
      handled()
      actions.duplicate(current.id)
    } else if (mod && e.key === '/' && current.kind === 'rule') {
      handled()
      actions.toggle(current.id)
    } else if (e.key === 'ArrowLeft' && current.kind === 'header' && !collapsed.has(current.id)) {
      handled()
      toggleSection(current.id)
    } else if (e.key === 'ArrowRight' && current.kind === 'header' && collapsed.has(current.id)) {
      handled()
      toggleSection(current.id)
    } else if (e.key === 'Escape') {
      handled()
      setSelected(null)
    }
  }

  // -------------------------------------------------------------------------

  if (rows.length === 0) {
    return (
      <Empty icon={<ListPlusIcon />} title="还没有规则">
        规则从上到下匹配，命中第一条就决定连接走哪个出口。在上面选一个规则集合或分类，添加第一条。
      </Empty>
    )
  }
  if (items.length === 0 && filter) {
    return (
      <Empty icon={<SearchXIcon />} title="没有匹配的规则">
        换个关键词试试，可以搜规则集合、分类或出口的名称。
      </Empty>
    )
  }

  const virtual = virtualizer.getVirtualItems()
  const sticky = active ? -1 : stickyRef.current
  // The next section's header pushes the stuck one up rather than sliding under it.
  const stuck = virtual.find((v) => v.index === sticky)
  const nextHeader = virtual.find((v) => v.index > sticky && items[v.index]?.row.kind === 'header')
  const push =
    stuck && nextHeader
      ? Math.min(0, nextHeader.start - (virtualizer.scrollOffset ?? 0) - stuck.size)
      : 0

  return (
    <DndContext
      sensors={sensors}
      collisionDetection={closestCenter}
      modifiers={[restrictToVerticalAxis]}
      measuring={{ droppable: { strategy: MeasuringStrategy.Always } }}
      onDragStart={onDragStart}
      onDragEnd={onDragEnd}
      onDragCancel={() => setActive(null)}
    >
      <SortableContext items={ids} strategy={verticalListSortingStrategy}>
        <div
          ref={scrollRef}
          tabIndex={0}
          onKeyDown={onKeyDown}
          aria-label="规则列表"
          className="min-h-0 flex-1 overflow-y-auto outline-none [overflow-anchor:none]"
        >
          <div className="relative w-full" style={{ height: virtualizer.getTotalSize() }}>
            {virtual.map((v) => {
              const item = items[v.index]
              if (!item) return null
              const row = item.row
              const isSticky = v.index === sticky && row.kind === 'header'
              const parts = row.kind === 'rule' ? splitRule(row.raw) : null
              const pinned = item.pos === firstMatch
              return (
                <div
                  key={v.key}
                  data-index={v.index}
                  ref={virtualizer.measureElement}
                  className={isSticky ? 'sticky top-0 z-[2]' : 'absolute top-0 left-0 w-full'}
                  style={{ transform: `translateY(${isSticky ? push : v.start}px)` }}
                >
                  <Sortable id={row.id} disabled={!draggable || pinned}>
                    {(drag) =>
                      row.kind === 'header' ? (
                        <HeaderLine
                          id={row.id}
                          text={row.text}
                          count={counts.get(row.id)?.count ?? 0}
                          disabledCount={counts.get(row.id)?.disabled ?? 0}
                          collapsed={!filter && (collapseAll || collapsed.has(row.id))}
                          editing={editing === row.id}
                          selected={selected === row.id}
                          sticky={isSticky}
                          drag={drag}
                          draggable={draggable}
                          onToggle={toggleSection}
                          onSelect={select}
                          onStartEdit={actions.startEdit}
                          onCommit={commitHeader}
                          onCancel={actions.cancelEdit}
                          onRemove={actions.remove}
                          add={
                            readOnly ? undefined : (
                              <SectionAdd section={row.id} title={headerTitle(row.text)} />
                            )
                          }
                        />
                      ) : (
                        <RuleLine
                          id={row.id}
                          raw={row.raw}
                          note={row.note}
                          index={row.index}
                          disabled={Boolean(row.disabled)}
                          unreachable={firstMatch >= 0 && item.pos > firstMatch && !row.disabled}
                          pinned={pinned}
                          selected={selected === row.id}
                          flash={flash === row.id}
                          problems={
                            row.index >= 0
                              ? (problems.get(row.index) ?? EMPTY_DIAGNOSTICS)
                              : EMPTY_DIAGNOSTICS
                          }
                          set={parts?.type === 'RULE-SET' ? sets.get(parts.payload) : undefined}
                          state={parts?.type === 'RULE-SET' ? ruleSets?.[parts.payload] : undefined}
                          targetKind={targetKind(parts?.target ?? '')}
                          section={filter && item.section ? titles.get(item.section) : undefined}
                          drag={drag}
                          draggable={draggable}
                          actions={actions}
                        />
                      )
                    }
                  </Sortable>
                </div>
              )
            })}
          </div>
          {!filter && firstMatch < 0 && !readOnly && <NoMatch />}
        </div>
      </SortableContext>
      <DragOverlay dropAnimation={null}>
        {active ? (
          <DragPreview
            header={active.kind === 'header'}
            text={active.kind === 'header' ? active.text : active.raw}
            label={
              active.kind === 'rule' ? sets.get(splitRule(active.raw).payload)?.name : undefined
            }
          />
        ) : null}
      </DragOverlay>
      <Dialog open={dialog !== null} onOpenChange={(o) => !o && setDialog(null)}>
        {dialog && (
          <RuleDialog
            key={dialog.id}
            rule={dialog}
            onDone={(id) => {
              setDialog(null)
              if (id) select(id)
              focusList()
            }}
          />
        )}
      </Dialog>
      <Dialog open={sheet !== null} onOpenChange={(o) => !o && setSheet(null)}>
        {sheet && (
          <RuleSetSheet key={sheet.set?.id ?? '+'} target={sheet} onDone={() => setSheet(null)} />
        )}
      </Dialog>
    </DndContext>
  )
}

/** Mihomo connects directly when no rule matches; most configs want a MATCH at the end. */
function NoMatch() {
  const doc = useDoc()
  const [target, setTarget] = useState('')
  const groups = outboundNames(doc).groups
  return (
    <div className="flex flex-wrap items-center gap-2 border-t border-dashed bg-warning/5 px-4 py-3 text-sm">
      <span className="text-muted-foreground">
        没有兜底规则（MATCH）：没命中任何规则的连接会
        <strong className="font-medium text-foreground">直连</strong>。
      </span>
      <div className="ml-auto flex items-center gap-2">
        <OutboundPicker
          value={target || groups[0] || 'DIRECT'}
          onChange={setTarget}
          className="h-8 w-44"
          align="end"
        />
        <Button
          size="sm"
          variant="outline"
          onClick={() => {
            const to = target || groups[0] || 'DIRECT'
            mutateRows(`添加 MATCH,${to}`, (rows) => {
              rows.push({
                kind: 'rule',
                id: 'match',
                raw: `MATCH,${to}`,
                note: '',
                index: -1,
                node: null,
              })
            })
          }}
        >
          添加兜底规则
        </Button>
      </div>
    </div>
  )
}
