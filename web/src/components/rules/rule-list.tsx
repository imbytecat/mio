import {
  closestCenter,
  DndContext,
  DragOverlay,
  MeasuringStrategy,
  PointerSensor,
  useSensor,
  useSensors,
  type DragEndEvent,
} from '@dnd-kit/core'
import { restrictToVerticalAxis } from '@dnd-kit/modifiers'
import {
  SortableContext,
  verticalListSortingStrategy,
  type SortingStrategy,
} from '@dnd-kit/sortable'
import { useQuery } from '@tanstack/react-query'
import { defaultRangeExtractor, useVirtualizer, type Range } from '@tanstack/react-virtual'
import { ListPlusIcon, SearchXIcon } from 'lucide-react'
import {
  useCallback,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  type FocusEvent,
  type KeyboardEvent,
  type ReactNode,
} from 'react'
import { toast } from 'sonner'
import { navigate } from 'wouter/use-browser-location'
import { create } from 'zustand'
import { persist } from 'zustand/middleware'

import { OutboundPicker } from '@/components/outbound-picker'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { Empty } from '@/components/ui/misc'
import { useRow, type SortableRow } from '@/components/ui/sortable'
import { request, useIntentOf } from '@/lib/intent'
import { queries } from '@/lib/query'
import {
  allRules,
  findEntry,
  groupsOf,
  groupWith,
  isMatch,
  matchRule,
  moveEntry,
  newRuleGroup,
  newRuleItem,
  removeEntry,
  ruleType,
  splitRule,
  ungroup,
  withTarget,
  type RuleEntry,
  type RuleGroup,
  type RuleItem,
} from '@/lib/rules'
import { setsByName } from '@/lib/rulesets'
import type { Diagnostic, RuleSet } from '@/lib/types'
import { finds, isMac } from '@/lib/utils'
import { BUILTINS, outboundNames } from '@/lib/yaml'
import { undoAction, useDiagnostics, useDoc, useEditor, useOutboundNames } from '@/store/editor'

import { GroupAdd } from './add-rule'
import { geoHint } from './condition'
import { RuleGroupDialog } from './group-dialog'
import {
  editRules,
  GONE,
  groupFrom,
  landing,
  landingGroup,
  moveToEnd,
  rowsOf,
  rulesNow,
  type Row,
} from './model'
import { RuleDialog } from './rule-dialog'
import {
  DragPreview,
  EmptyLine,
  GroupLine,
  RuleLine,
  type RuleActions,
  type TargetKind,
} from './rule-row'

/** Whether a search finds an entry: by what it says, or the set it uses. */
function matches(entry: RuleEntry, search: string, sets: Map<string, RuleSet>): boolean {
  if (entry.kind === 'group') return finds(search, entry.name, entry.note)
  const { type, payload } = splitRule(entry.raw)
  const set = type === 'RULE-SET' ? sets.get(payload) : undefined
  const about = [ruleType(type)?.label, geoHint(type, payload), set?.name, set?.note]
  return finds(search, entry.raw, entry.note, ...about)
}

function Sortable({
  id,
  disabled,
  fixed,
  children,
}: {
  id: string
  disabled: boolean
  fixed: boolean
  children: (drag: SortableRow) => ReactNode
}) {
  return children(useRow(id, disabled, fixed))
}

const NONE: Diagnostic[] = []

/** Folded groups per profile, by id, kept across visits. */
const useFolds = create<{ folds: Record<string, string[]> }>()(
  persist(() => ({ folds: {} }), { name: 'mio-folds' }),
)

/** Changes which groups are folded, forgetting those that are gone. */
export function setFolds(fn: (folded: string[]) => string[]) {
  const { profileId } = useEditor.getState()
  if (!profileId) return
  const groups = new Set(groupsOf(rulesNow()).map((g) => g.id))
  useFolds.setState(({ folds }) => ({
    folds: { ...folds, [profileId]: fn(folds[profileId] ?? []).filter((id) => groups.has(id)) },
  }))
}

const unfold = (id: string) => setFolds((folded) => folded.filter((x) => x !== id))

const NO_FOLDS: string[] = []

/** What a dialog is open for: an entry, or a new group on top or from a rule on. */
type Editing = RuleEntry | { kind: 'new-group'; from: string | null }

export function RuleList({
  entries,
  filter,
  clearFilter,
  readOnly,
}: {
  entries: RuleEntry[]
  filter: string
  clearFilter: () => void
  readOnly: boolean
}) {
  const profileId = useEditor((s) => s.profileId)
  const ruleSets = useEditor((s) => s.inspection?.ruleSets)
  const diagnostics = useDiagnostics()
  const doc = useDoc()
  const library = useQuery(queries.ruleSets)
  const sets = useMemo(() => setsByName(doc, library.data), [doc, library.data])

  const folds = useFolds((s) => (profileId ? s.folds[profileId] : undefined) ?? NO_FOLDS)
  const [selected, setSelected] = useState<string | null>(null)
  const [editing, setEditing] = useState<Editing | null>(null)
  const [flash, setFlash] = useState<string | null>(null)
  const [dragged, setDragged] = useState<RuleEntry | null>(null)
  const [over, setOver] = useState<string | null>(null)
  const [pendingScroll, setPendingScroll] = useState<string | null>(null)
  const listId = useId()

  // Groups are dragged past whole groups.
  const foldAll = dragged?.kind === 'group'
  const rows = useMemo(
    () =>
      rowsOf(
        entries,
        (g) => foldAll || folds.includes(g.id),
        filter ? (e) => matches(e, filter, sets) : undefined,
      ),
    [entries, folds, foldAll, filter, sets],
  )
  const ids = useMemo(() => rows.map((r) => r.id), [rows])
  const draggable = !filter && !readOnly

  // Lookups for rendering.
  const groups = useMemo(() => groupsOf(entries), [entries])
  const match = useMemo(() => matchRule(entries), [entries])
  const problems = useMemo(() => {
    const m = new Map<RuleEntry | undefined, Diagnostic[]>()
    for (const d of diagnostics) {
      const entry = findEntry(entries, d.path)
      m.set(entry, [...(m.get(entry) ?? NONE), d])
    }
    return m
  }, [diagnostics, entries])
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

  // Latest values for the stable action callbacks.
  const state = useRef({ entries, rows, selected })
  state.current = { entries, rows, selected }

  // -------------------------------------------------------------------------
  // Virtual list with the head of the current group at the top

  const scrollRef = useRef<HTMLDivElement>(null)
  const gridRef = useRef<HTMLDivElement>(null)
  /** Of each row, the one with the head of its group; -1 outside of groups. */
  const heads = useMemo(() => {
    let head = -1
    return rows.map((row, i) => {
      if (row.kind === 'group') head = i
      return row.group ? head : -1
    })
  }, [rows])
  const stickyRef = useRef(-1)
  const from = dragged ? ids.indexOf(dragged.id) : -1
  const rangeExtractor = useCallback(
    (range: Range) => {
      stickyRef.current = heads[range.startIndex] ?? -1
      const next = new Set([...defaultRangeExtractor(range), stickyRef.current, from])
      next.delete(-1)
      return [...next].sort((a, b) => a - b)
    },
    [heads, from],
  )
  const virtualizer = useVirtualizer({
    count: rows.length,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => 36,
    overscan: 12,
    getItemKey: (i) => ids[i] ?? i,
    rangeExtractor,
  })

  const scrollTo = useCallback(
    (id: string, align: 'auto' | 'center' = 'auto') => {
      const i = state.current.rows.findIndex((r) => r.id === id)
      if (i >= 0) virtualizer.scrollToIndex(i, { align })
    },
    [virtualizer],
  )

  useEffect(() => {
    if (pendingScroll && ids.includes(pendingScroll)) {
      scrollTo(pendingScroll, 'center')
      setPendingScroll(null)
    }
  }, [ids, pendingScroll, scrollTo])

  /** Selects an entry and scrolls to it, opening the group it is in. */
  const show = useCallback((entry: RuleEntry | null) => {
    if (!entry) return
    const top = findEntry(rulesNow(), entry.path.slice(0, 2))
    if (top?.kind === 'group' && entry.kind === 'rule') unfold(top.id)
    setSelected(entry.id)
    setPendingScroll(entry.id)
  }, [])

  // What the tester, a problem or another page asks for.
  useIntentOf('rule', ({ at }) => {
    const entry =
      typeof at === 'number'
        ? allRules(entries).find((r) => r.index === at)
        : findEntry(entries, at)
    if (!entry) return
    clearFilter()
    show(entry)
    setFlash(entry.id)
  })

  useEffect(() => {
    if (!flash) return
    const t = setTimeout(() => setFlash(null), 1600)
    return () => clearTimeout(t)
  }, [flash])

  // -------------------------------------------------------------------------
  // Actions

  const focusList = () => gridRef.current?.focus({ preventScroll: true })
  /** As a menu or dialog closes: what had the focus before may be gone by now. */
  const focusAfter = (e: Event) => {
    if (!gridRef.current) return
    e.preventDefault()
    focusList()
  }

  const actions: RuleActions = useMemo(() => {
    const find = (id: string) => findEntry(state.current.entries, id)
    /** Edits one entry and goes on with what fn returns. */
    const change = (
      label: string,
      id: string,
      fn: (entry: RuleEntry, entries: RuleEntry[]) => RuleEntry | null | void,
    ) =>
      editRules(label, (entries) => {
        const entry = findEntry(entries, id)
        return entry && fn(entry, entries)
      })
    const select = (id: string | undefined) => id && setSelected(id)
    return {
      select,
      edit: (id) => {
        const entry = find(id)
        if (readOnly || !entry) return
        setSelected(id)
        setEditing(entry)
      },
      editSet: (set) => {
        navigate('/rulesets')
        request({ kind: 'ruleset', id: set.id })
      },
      toggle: (id) => {
        const was = find(id)
        if (!was) return
        const what = was.kind === 'group' ? `分组「${was.name}」` : `规则 ${was.raw}`
        const { entry } = change(`${was.disabled ? '启用' : '停用'}${what}`, id, (entry) => {
          entry.disabled = !entry.disabled
          return entry
        })
        select(entry?.id)
      },
      duplicate: (id) => {
        const { entry } = change('复制规则', id, (entry, entries) => {
          if (entry.kind !== 'rule' || isMatch(entry)) return
          const { raw, note, disabled } = entry
          const copy = { ...newRuleItem(raw), note, disabled }
          moveEntry(entries, copy, 'below', entry)
          return copy
        })
        select(entry?.id)
      },
      retarget: (id, target) => {
        const { entry } = change(`规则出口变更为 ${target}`, id, (entry) => {
          if (entry.kind === 'rule') entry.raw = withTarget(entry.raw, target)
          return entry
        })
        select(entry?.id)
        // The row is another one under its new text, and the picker with the focus is gone.
        requestAnimationFrame(focusList)
      },
      moveTop: (id) => {
        const { entry } = change('移至顶部', id, (entry, entries) => {
          removeEntry(entries, entry)
          entries.unshift(entry)
          return entry
        })
        show(entry)
      },
      moveEnd: (id) => {
        const { entry } = change('移至末尾', id, (entry, entries) => {
          moveToEnd(entries, entry)
          return entry
        })
        show(entry)
      },
      moveInto: (id, group) => {
        const name = group && find(group)
        const label = name && name.kind === 'group' ? `移到分组「${name.name}」` : '移出分组'
        const { entry } = change(label, id, (entry, entries) => {
          const to = group === null ? groupWith(entries, entry) : findEntry(entries, group)
          if (!to) return
          moveEntry(entries, entry, group === null ? 'below' : 'last', to)
          return entry
        })
        show(entry)
      },
      groupFrom: (id) => setEditing({ kind: 'new-group', from: id }),
      remove: (id, rules) => {
        const was = find(id)
        if (!was) return
        const keep = was.kind === 'group' && was.rules.length > 0 && !rules
        // The row to go on with: the next one that stays, or the one before.
        const { rows } = state.current
        const at = rows.findIndex((r) => r.id === id)
        const stays = (r: Row) => r.id !== id && r.kind !== 'empty' && (keep || r.group?.id !== id)
        const next = rows.slice(at).find(stays) ?? rows.slice(0, at).findLast(stays)
        const label =
          was.kind === 'rule'
            ? `删除规则 ${was.raw}`
            : `${keep ? '取消' : '删除'}分组「${was.name}」`
        const { ok, entry } = change(label, id, (entry, entries) => {
          const beside = next && findEntry(entries, next.id)
          if (entry.kind === 'group' && keep) ungroup(entries, entry)
          else removeEntry(entries, entry)
          return beside ?? null
        })
        if (!ok) return
        setSelected(entry?.id ?? null)
        focusList()
        const said =
          was.kind === 'rule'
            ? '已删除规则'
            : keep
              ? '已取消分组，规则仍在原来的位置'
              : `已删除分组「${was.name}」${was.rules.length > 0 ? `和 ${was.rules.length} 条规则` : ''}`
        toast(said, { action: undoAction() })
      },
      fold: (id) =>
        setFolds((folded) =>
          folded.includes(id) ? folded.filter((x) => x !== id) : [...folded, id],
        ),
      menuClosed: (id, e) => {
        if (state.current.selected !== id) focusAfter(e)
      },
    }
  }, [readOnly, show])

  useIntentOf('new-rule-group', () => {
    if (!readOnly) setEditing({ kind: 'new-group', from: null })
  })

  const closeDialog = () => setEditing(null)

  const saveGroup = (name: string, note: string) => {
    if (editing?.kind === 'group') {
      const was = editing
      const { ok, entry } = editRules(`编辑分组「${name}」`, (entries) => {
        const group = findEntry(entries, was.id)
        if (group?.kind !== 'group') return
        if (name !== was.name) group.name = name
        if (note !== was.note) group.note = note
        return group
      })
      if (ok && !entry) toast.error(`这个分组${GONE}`)
      if (!entry) return
      // It stays folded under its new name.
      if (entry.id !== was.id && folds.includes(was.id)) setFolds((f) => [...f, entry.id])
      setSelected(entry.id)
    } else if (editing?.kind === 'new-group') {
      const { from } = editing
      const { ok, entry } = editRules(`新建分组「${name}」`, (entries) => {
        const group = newRuleGroup(name, note)
        const rule = from === null ? null : findEntry(entries, from)
        if (rule?.kind === 'rule') groupFrom(entries, rule, group)
        else if (from === null) entries.unshift(group)
        else return
        return group
      })
      if (ok && !entry) toast.error(`起始规则${GONE}`)
      if (!entry) return
      unfold(entry.id)
      show(entry)
    }
    closeDialog()
  }

  // -------------------------------------------------------------------------
  // Moving

  /** Moves a row to the place of another one, as dragging does. */
  const drop = (rows: Row[], from: number, to: number) => {
    const at = landing(rows, from, to, match)
    const moved = rows[from]?.entry
    if (!at || !moved || moved === match) return
    const label = moved.kind === 'group' ? `移动分组「${moved.name}」` : `移动规则 ${moved.raw}`
    const { entry } = editRules(label, (entries) => {
      const [entry, to] = [findEntry(entries, moved.id), findEntry(entries, at.to.id)]
      if (!entry || !to) return
      moveEntry(entries, entry, at.where, to)
      return entry
    })
    show(entry)
  }

  const sensors = useSensors(useSensor(PointerSensor, { activationConstraint: { distance: 4 } }))

  const stopDragging = () => {
    setDragged(null)
    setOver(null)
  }

  const onDragEnd = (e: DragEndEvent) => {
    stopDragging()
    if (e.over) drop(rows, ids.indexOf(String(e.active.id)), ids.indexOf(String(e.over.id)))
  }

  /** The final MATCH stays where it is; what is dropped on it comes before it. */
  const last = match ? ids.indexOf(match.id) : -1
  const strategy = useCallback<SortingStrategy>(
    (args) =>
      verticalListSortingStrategy({
        ...args,
        overIndex: args.activeIndex < last ? Math.min(args.overIndex, last - 1) : args.overIndex,
      }),
    [last],
  )

  /** The group a dragged rule is in if it is dropped now. */
  const overAt = over === null ? null : landing(rows, from, ids.indexOf(over), match)
  const landsIn = overAt ? landingGroup(entries, overAt) : dragged && groupWith(entries, dragged)

  // -------------------------------------------------------------------------
  // Keyboard

  /** Keys act on the selected row, so that is the one with the focus in it. */
  const onFocus = (e: FocusEvent<HTMLDivElement>) => {
    const list = e.currentTarget
    const row = e.target.closest<HTMLElement>('[data-row]')
    if (row && list.contains(row)) setSelected(row.dataset.row!)
    else if (e.target === list && list.matches(':focus-visible') && !ids.includes(selected ?? ''))
      setSelected(rows[virtualizer.range?.startIndex ?? 0]?.id ?? null)
  }

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    // Only for the list itself, not for popovers rendered from its rows.
    if (!e.currentTarget.contains(e.target as Node) || e.defaultPrevented) return
    const target = e.target as HTMLElement
    if (target.closest('input, textarea, [contenteditable="true"]')) return
    if (target !== e.currentTarget && (e.key === 'Enter' || e.key === ' ')) return
    const mod = isMac ? e.metaKey : e.ctrlKey
    const shown = rows.filter((r) => r.kind !== 'empty')
    const at = shown.findIndex((r) => r.id === selected)
    const current = shown[at]?.entry
    const go = (i: number) => {
      const row = shown[Math.max(0, Math.min(shown.length - 1, i))]
      if (!row) return
      setSelected(row.id)
      scrollTo(row.id)
      focusList()
    }
    const handled = () => {
      e.preventDefault()
      e.stopPropagation()
    }
    const step = e.key === 'ArrowDown' ? 1 : e.key === 'ArrowUp' ? -1 : 0
    if (step && e.altKey && current && draggable) {
      handled()
      // Groups move past whole groups, folded as they are while dragging one.
      const list = current.kind === 'group' ? rowsOf(entries, () => true) : rows
      const from = list.findIndex((r) => r.id === current.id)
      drop(list, from, from + step)
    } else if (e.key === 'ArrowDown' && !e.altKey && !mod) {
      handled()
      go(at + 1)
    } else if (e.key === 'ArrowUp' && !e.altKey && !mod) {
      handled()
      go(at < 0 ? shown.length - 1 : at - 1)
    } else if (e.key === 'Home') {
      handled()
      go(0)
    } else if (e.key === 'End') {
      handled()
      go(shown.length - 1)
    } else if (!current || readOnly) {
      return
    } else if (e.key === 'Enter') {
      handled()
      actions.edit(current.id)
    } else if (e.key === 'Delete' || (e.key === 'Backspace' && mod)) {
      handled()
      actions.remove(current.id)
    } else if (mod && e.key.toLowerCase() === 'd' && current.kind === 'rule') {
      handled()
      actions.duplicate(current.id)
    } else if (mod && e.key === '/') {
      handled()
      actions.toggle(current.id)
    } else if (
      current.kind === 'group' &&
      e.key === (folds.includes(current.id) ? 'ArrowRight' : 'ArrowLeft')
    ) {
      handled()
      actions.fold(current.id)
    } else if (e.key === 'Escape') {
      handled()
      setSelected(null)
    }
  }

  // -------------------------------------------------------------------------

  const dialogs = (
    <Dialog open={editing !== null} onOpenChange={(o) => !o && closeDialog()}>
      {editing?.kind === 'rule' && (
        <RuleDialog
          key={editing.id}
          rule={editing}
          onDone={(id) => {
            closeDialog()
            if (id) setSelected(id)
          }}
          onCloseAutoFocus={focusAfter}
        />
      )}
      {(editing?.kind === 'group' || editing?.kind === 'new-group') && (
        <RuleGroupDialog
          group={editing.kind === 'group' ? editing : null}
          onSave={saveGroup}
          onCancel={closeDialog}
          onCloseAutoFocus={focusAfter}
        />
      )}
    </Dialog>
  )

  if (entries.length === 0) {
    return (
      <>
        <Empty icon={<ListPlusIcon />} title="暂无分流规则">
          输入域名并选择出口。
        </Empty>
        {dialogs}
      </>
    )
  }
  if (rows.length === 0) {
    return (
      <Empty icon={<SearchXIcon />} title="未找到匹配的规则">
        可按域名、规则集、出口、备注或分组名称搜索。
      </Empty>
    )
  }

  const virtual = virtualizer.getVirtualItems()
  const active = virtual.find((v) => ids[v.index] === selected)
  const sticky = dragged ? -1 : stickyRef.current
  // What comes after the group pushes its head up rather than sliding under it.
  const stuck = virtual.find((v) => v.index === sticky)
  const next = virtual.find((v) => v.index > sticky && heads[v.index] !== sticky)
  const push =
    stuck && next ? Math.min(0, next.start - (virtualizer.scrollOffset ?? 0) - stuck.size) : 0

  const isFolded = (group: RuleGroup) => !filter && (foldAll || folds.includes(group.id))
  const line = (row: Row, drag: SortableRow, isSticky: boolean) => {
    if (row.kind === 'empty') return <EmptyLine drag={drag} />
    const shared = { selected: selected === row.id, drag, actions }
    if (row.kind === 'group') {
      const folded = isFolded(row.entry)
      const hidden = folded ? row.entry.rules : []
      return (
        <GroupLine
          {...shared}
          group={row.entry}
          folded={folded}
          sticky={isSticky}
          problems={[row.entry, ...hidden].flatMap((e) => problems.get(e) ?? NONE)}
          add={readOnly ? undefined : <GroupAdd group={row.entry} />}
        />
      )
    }
    const rule: RuleItem = row.entry
    const { type, payload, target } = splitRule(rule.raw)
    return (
      <RuleLine
        {...shared}
        rule={rule}
        group={row.group}
        groups={groups}
        indent={drag.dragging ? landsIn !== null : row.group !== null}
        unreachable={match !== undefined && rule.index > match.index}
        pinned={rule === match}
        flash={flash === row.id}
        problems={problems.get(rule) ?? NONE}
        set={type === 'RULE-SET' ? sets.get(payload) : undefined}
        state={type === 'RULE-SET' ? ruleSets?.[payload] : undefined}
        targetKind={targetKind(target)}
      />
    )
  }

  return (
    <DndContext
      sensors={sensors}
      collisionDetection={closestCenter}
      modifiers={[restrictToVerticalAxis]}
      measuring={{ droppable: { strategy: MeasuringStrategy.Always } }}
      onDragStart={(e) => setDragged(findEntry(entries, String(e.active.id)) ?? null)}
      onDragOver={(e) => setOver(e.over ? String(e.over.id) : null)}
      onDragEnd={onDragEnd}
      onDragCancel={stopDragging}
    >
      <SortableContext items={ids} strategy={strategy}>
        <div ref={scrollRef} className="min-h-0 flex-1 overflow-y-auto [overflow-anchor:none]">
          <div
            ref={gridRef}
            role="treegrid"
            aria-label="规则列表"
            aria-rowcount={rows.length}
            aria-activedescendant={active && `${listId}-${active.index}`}
            tabIndex={0}
            onFocus={onFocus}
            onKeyDown={onKeyDown}
            className="relative w-full outline-none"
            style={{ height: virtualizer.getTotalSize() }}
          >
            {virtual.map((v) => {
              const row = rows[v.index]
              if (!row) return null
              const isSticky = v.index === sticky
              return (
                <div
                  key={v.key}
                  id={`${listId}-${v.index}`}
                  role="row"
                  aria-rowindex={v.index + 1}
                  aria-level={row.group && row.kind !== 'group' ? 2 : 1}
                  aria-selected={row.id === selected}
                  aria-expanded={row.kind === 'group' ? !isFolded(row.entry) : undefined}
                  data-index={v.index}
                  ref={virtualizer.measureElement}
                  className={isSticky ? 'sticky top-0 z-[2]' : 'absolute top-0 left-0 w-full'}
                  style={{ transform: `translateY(${isSticky ? push : v.start}px)` }}
                >
                  <Sortable
                    id={row.id}
                    fixed={row.kind === 'empty' || row.entry === match}
                    disabled={!draggable}
                  >
                    {(drag) => line(row, drag, isSticky)}
                  </Sortable>
                </div>
              )
            })}
          </div>
          {!filter && !match && !readOnly && <NoMatch />}
        </div>
      </SortableContext>
      <DragOverlay dropAnimation={null}>
        {dragged && (
          <DragPreview
            entry={dragged}
            into={landsIn}
            label={
              dragged.kind === 'rule' ? sets.get(splitRule(dragged.raw).payload)?.name : undefined
            }
          />
        )}
      </DragOverlay>
      {dialogs}
    </DndContext>
  )
}

/** Without a matching rule, clients connect directly; most configs want a MATCH at the end. */
function NoMatch() {
  const doc = useDoc()
  const [target, setTarget] = useState('')
  const to = target || outboundNames(doc).groups[0] || 'DIRECT'
  return (
    <div className="flex flex-wrap items-center gap-2 border-t border-dashed bg-warning/5 px-4 py-3 text-sm">
      <span className="text-muted-foreground">
        未设置默认规则（MATCH），未匹配的连接将
        <strong className="font-medium text-foreground">直连</strong>。
      </span>
      <div className="ml-auto flex items-center gap-2">
        <OutboundPicker value={to} onChange={setTarget} className="h-8 w-44" align="end" />
        <Button
          size="sm"
          variant="outline"
          onClick={() =>
            editRules(`添加 MATCH,${to}`, (entries) => {
              entries.push(newRuleItem(`MATCH,${to}`))
            })
          }
        >
          添加默认规则
        </Button>
      </div>
    </div>
  )
}
