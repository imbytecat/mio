import { AlertTriangleIcon, ChevronRightIcon, InfoIcon, RotateCcwIcon } from 'lucide-react'
import { useId, useMemo, type ReactNode } from 'react'
import type { YAMLMap } from 'yaml'
import { create } from 'zustand'
import { persist } from 'zustand/middleware'

import { levelOf, messagesOf } from '@/components/problems'
import { CommitInput, intProblem } from '@/components/ui/commit-input'
import { Segmented, Select, Switch, Tooltip, type Option } from '@/components/ui/menu'
import type { Diagnostic } from '@/lib/types'
import { cn } from '@/lib/utils'
import { asBool, keyOf, move, renameKey, str, type Doc } from '@/lib/yaml'
import { change, diagnosticsAt, useDiagnostics, useDoc } from '@/store/editor'

import { ListEditor, MapEditor, type MapEntry } from './editors'
import {
  asList,
  commit,
  ensureMapAt,
  itemsOf,
  mapAt,
  plainOf,
  useLocked,
  useSetting,
  writeAt,
  writeEntry,
  writeListAt,
  type Path,
} from './model'

const last = (path: Path) => String(path.at(-1))

/** "启用 TUN", "启用域名嗅探": a space only next to Latin text. */
export function phrase(verb: string, noun: string): string {
  return /^[\w-]/.test(noun) ? `${verb} ${noun}` : `${verb}${noun}`
}

// Layout ----------------------------------------------------------------------

export function Notice({
  children,
  tone = 'warning',
}: {
  children: ReactNode
  tone?: 'warning' | 'danger' | 'info' | undefined
}) {
  const Icon = tone === 'info' ? InfoIcon : AlertTriangleIcon
  return (
    <div
      className={cn(
        'flex items-start gap-2 rounded-lg px-3 py-2 text-xs leading-relaxed',
        tone === 'warning' && 'tone tone-amber',
        tone === 'danger' && 'tone tone-red',
        tone === 'info' && 'bg-muted text-muted-foreground',
      )}
    >
      <Icon className="mt-0.5 size-3.5 shrink-0" />
      <div className="min-w-0 flex-1">{children}</div>
    </div>
  )
}

/** A notice as a row of its own inside a section. */
export function SectionNotice(props: Parameters<typeof Notice>[0]) {
  return (
    <div className="px-4 py-3">
      <Notice {...props} />
    </div>
  )
}

/** The sections folded or unfolded by hand, kept across visits. */
const useSections = create<{ open: Record<string, boolean> }>()(
  persist(() => ({ open: {} }), { name: 'mio-form-sections' }),
)

export interface Enable {
  /** The block's own switch, e.g. ['tun', 'enable']. */
  path: Path
  def: boolean
  /** What it turns on, for undo: "TUN", "域名嗅探". */
  label: string
}

/** On a folded section too, where the rows that say more are out of sight. */
const PROBLEM_DOT =
  'hidden size-1.5 rounded-full group-has-data-[problem=warning]/section:block group-has-data-[problem=warning]/section:bg-warning group-has-data-[problem=error]/section:block group-has-data-[problem=error]/section:bg-destructive'

/** A settings card: a title that folds it, an optional on/off switch, then rows. */
export function Section({
  id,
  title,
  description,
  enable,
  defaultOpen = true,
  children,
}: {
  id: string
  title: ReactNode
  description?: ReactNode | undefined
  enable?: Enable | undefined
  defaultOpen?: boolean | undefined
  children: ReactNode
}) {
  const open = useSections((s) => s.open[id]) ?? defaultOpen
  const toggle = () => useSections.setState((s) => ({ open: { ...s.open, [id]: !open } }))
  const content = useId()
  return (
    <section className="group/section rounded-xl border bg-card text-card-foreground shadow-xs">
      <div className="flex items-center gap-3 py-3 pr-4 pl-3">
        <button
          type="button"
          data-fold
          aria-expanded={open}
          aria-controls={content}
          onClick={toggle}
          className="flex min-w-0 flex-1 items-center gap-2 rounded-md py-0.5 text-left outline-none focus-visible:ring-2 focus-visible:ring-ring/40"
        >
          <ChevronRightIcon
            className={cn(
              'size-4 shrink-0 text-muted-foreground/70 transition-transform duration-200',
              open && 'rotate-90',
            )}
          />
          <span className="min-w-0">
            <span className="flex flex-wrap items-center gap-x-2 text-sm font-semibold tracking-tight">
              {title}
              <span role="img" aria-label="有问题" className={PROBLEM_DOT} />
            </span>
            {description && (
              <span className="block text-xs leading-relaxed text-muted-foreground">
                {description}
              </span>
            )}
          </span>
        </button>
        {enable && <EnableSwitch {...enable} />}
      </div>
      {/* Folded rows stay on the page: they tell whether something is wrong. */}
      <div
        id={content}
        inert={!open}
        className={cn(
          'grid grid-cols-1 transition-[grid-template-rows] duration-200 ease-out',
          open ? 'grid-rows-[1fr]' : 'grid-rows-[0fr]',
        )}
      >
        <div className="min-h-0 overflow-clip rounded-b-xl">
          <div className="divide-y border-t">
            {enable && <OffNote {...enable} />}
            {children}
          </div>
        </div>
      </div>
    </section>
  )
}

function EnableSwitch({ path, def, label }: Enable) {
  const { value } = useSetting(path)
  const locked = useLocked()
  const on = asBool(value) ?? def
  return (
    <Switch
      checked={on}
      disabled={locked}
      aria-label={phrase('启用', label)}
      onCheckedChange={(v) => commit(path, v, phrase(v ? '启用' : '停用', label))}
    />
  )
}

function OffNote({ path, def }: Enable) {
  const { value } = useSetting(path)
  if (asBool(value) ?? def) return null
  return (
    <p className="bg-muted/40 px-4 py-2 text-xs text-muted-foreground">
      当前功能未启用，相关设置暂不生效。
    </p>
  )
}

// Rows ------------------------------------------------------------------------

function ResetButton({ onClick, label }: { onClick: () => void; label: string }) {
  return (
    <Tooltip content="恢复默认">
      <button
        type="button"
        onClick={onClick}
        aria-label={`${label}恢复默认`}
        className="flex size-6 shrink-0 items-center justify-center rounded text-muted-foreground opacity-0 transition-opacity outline-none group-hover/row:opacity-100 hover:bg-accent hover:text-foreground focus-visible:opacity-100 focus-visible:ring-2 focus-visible:ring-ring/40 [@media(hover:none)]:opacity-100"
      >
        <RotateCcwIcon className="size-3.5" />
      </button>
    </Tooltip>
  )
}

/** What the row of a setting is found by, see FormPage. */
export const settingId = (path: Path) => path.join('/')

/** What is wrong with a setting, apart from what the page offers to move. */
function useProblems(path: Path | undefined): Diagnostic[] {
  const all = useDiagnostics()
  return path ? diagnosticsAt(all, ...path).filter((d) => d.fix !== 'adopt') : []
}

/** A long list may have mistakes all over. */
const SAID = 3

export function ProblemNotice({ problems }: { problems: Diagnostic[] }) {
  const messages = messagesOf(problems)
  return (
    <Notice tone={levelOf(problems) === 'error' ? 'danger' : 'warning'}>
      {messages.slice(0, SAID).map((message) => (
        <p key={message} className="wrap-anywhere">
          {message}
        </p>
      ))}
      {messages.length > SAID && <p>还有 {messages.length - SAID} 个问题</p>}
    </Notice>
  )
}

/**
 * One setting: label and a one-line hint on the left, the control on the
 * right. Stacked rows put a wide control (a list) under the label.
 */
export function Row({
  path,
  label,
  hint,
  htmlFor,
  stacked = false,
  inline = false,
  onReset,
  below,
  children,
}: {
  path: Path
  label: string
  hint?: ReactNode | undefined
  htmlFor?: string | undefined
  stacked?: boolean | undefined
  /** A small control (a switch) that stays beside the label on phones too. */
  inline?: boolean | undefined
  /** Shown when the key is set: removes it so the default applies. */
  onReset?: (() => void) | null | undefined
  /** Under the row: a warning, or controls that belong to it. */
  below?: ReactNode | undefined
  children?: ReactNode | undefined
}) {
  const problems = useProblems(path)
  const Label = htmlFor ? 'label' : 'span'
  return (
    <div className="group/row px-4 py-3" data-setting={settingId(path)}>
      <div
        className={cn(
          'flex gap-2',
          inline
            ? 'flex-row items-center gap-4 sm:gap-6'
            : stacked
              ? 'flex-col'
              : 'flex-col sm:flex-row sm:items-center sm:gap-6',
        )}
      >
        <div className="min-w-0 flex-1">
          <div className="flex min-h-6 items-center gap-2 max-sm:flex-wrap">
            <Label htmlFor={htmlFor} className="text-[13px] font-medium">
              {label}
            </Label>
            {/* The key as written in YAML, for those who know it. */}
            <code className="hidden truncate font-mono text-[11px] text-muted-foreground/70 opacity-0 transition-opacity group-hover/row:opacity-100 sm:inline">
              {last(path)}
            </code>
            {stacked && onReset && (
              <span className="ml-auto">
                <ResetButton onClick={onReset} label={label} />
              </span>
            )}
          </div>
          {hint && <p className="mt-0.5 text-xs leading-relaxed text-muted-foreground">{hint}</p>}
        </div>
        {stacked
          ? children
          : children && (
              <div className="flex shrink-0 items-center gap-1 sm:justify-end">
                {onReset && <ResetButton onClick={onReset} label={label} />}
                {children}
              </div>
            )}
      </div>
      {below && <div className="mt-2.5">{below}</div>}
      {problems.length > 0 && (
        <div data-problem={levelOf(problems)} className="mt-2.5">
          <ProblemNotice problems={problems} />
        </div>
      )}
    </div>
  )
}

export function SwitchRow({
  path,
  label,
  hint,
  def,
  own = false,
}: {
  path: Path
  label: string
  hint?: ReactNode | undefined
  def: boolean
  /** A client's own setting: its section only says what is not the default. */
  own?: boolean | undefined
}) {
  const { value, set } = useSetting(path)
  const locked = useLocked()
  const id = useId()
  const checked = asBool(value) ?? def
  return (
    <Row
      path={path}
      label={label}
      hint={hint}
      htmlFor={id}
      inline
      onReset={
        !locked && set && checked !== def
          ? () => commit(path, undefined, `${label}：恢复默认`)
          : null
      }
    >
      <Switch
        id={id}
        checked={checked}
        disabled={locked}
        onCheckedChange={(v) =>
          commit(path, own && v === def ? undefined : v, `${label}：${v ? '开' : '关'}`)
        }
      />
    </Row>
  )
}

export function TextRow({
  path,
  label,
  hint,
  placeholder,
  number,
  secret,
  wide = false,
  aside,
}: {
  path: Path
  label: string
  hint?: ReactNode | undefined
  /** Usually the default, shown while the key is not set. */
  placeholder?: string | undefined
  /** Whole numbers in a range. */
  number?: { min: number; max?: number } | undefined
  secret?: boolean | undefined
  wide?: boolean | undefined
  /** Next to the field, e.g. a generate button. */
  aside?: ReactNode | undefined
}) {
  const { value } = useSetting(path)
  const locked = useLocked()
  const id = useId()

  return (
    <Row path={path} label={label} hint={hint} htmlFor={id}>
      <div className={cn('flex w-full items-start gap-1.5', wide ? 'sm:w-80' : 'sm:w-60')}>
        <CommitInput
          id={id}
          mono
          className="h-8 placeholder:text-muted-foreground/60"
          value={str(value)}
          placeholder={placeholder}
          inputMode={number && 'numeric'}
          secret={secret}
          disabled={locked}
          validate={(text) => (number ? intProblem(text, number.min, number.max) : null)}
          onCommit={(text) => {
            if (text === '') commit(path, undefined, `${label}：清除`)
            else commit(path, number ? Number(text) : text, `修改「${label}」`)
          }}
        />
        {aside}
      </div>
    </Row>
  )
}

export function ChoiceRow<V extends string>({
  path,
  label,
  hint,
  def,
  options,
  segmented = false,
  own = false,
}: {
  path: Path
  label: string
  hint?: (ReactNode | ((value: V) => ReactNode)) | undefined
  def: V
  /** The option "" leaves the key out. */
  options: Option<V>[]
  /** Side by side buttons instead of a menu, for two to four short options. */
  segmented?: boolean | undefined
  /** A client's own setting: its section only says what is not the default. */
  own?: boolean | undefined
}) {
  const { value, set } = useSetting(path)
  const locked = useLocked()
  const id = useId()
  const raw = str(value)
  // Mio does not mind the case of common settings, a client may: "gVisor" is "gvisor".
  const match = options.find(
    (o) => o.value === raw || (!own && o.value.toLowerCase() === raw.toLowerCase()),
  )
  const unknown = raw !== '' && !match
  const current = match?.value ?? def

  const control = {
    // Shown as it is written, also when it is none of the options.
    value: unknown ? raw : current,
    onChange: (v: V) => {
      const said = options.find((o) => o.value === v)?.label
      commit(path, own && v === def ? undefined : v, `${label}：${said}`)
    },
  }
  const reset =
    !locked && set && (unknown || current !== def)
      ? () => commit(path, undefined, `${label}：恢复默认`)
      : null
  const shown = typeof hint === 'function' ? hint(current) : hint
  // Of common settings, the config's problems tell.
  const warning = unknown && own && (
    <Notice>
      当前值 <code className="font-mono">{raw}</code> 不在选项中，会原样交给客户端。
    </Notice>
  )

  return (
    <Row
      path={path}
      label={label}
      hint={shown}
      htmlFor={segmented ? undefined : id}
      onReset={reset}
      below={warning}
    >
      {segmented ? (
        <fieldset disabled={locked} className="contents">
          <Segmented {...control} options={options} className={cn(locked && 'opacity-50')} />
        </fieldset>
      ) : (
        <Select
          {...control}
          id={id}
          placeholder={raw}
          disabled={locked}
          size="sm"
          className="w-full sm:w-60"
          options={options.map((o) =>
            o.value === def ? { ...o, hint: o.hint ? `${o.hint} · 默认` : '默认' } : o,
          )}
        />
      )}
    </Row>
  )
}

export function ListRow({
  path,
  label,
  hint,
  def,
  placeholder,
  commas,
  coerce,
}: {
  path: Path
  label: string
  hint?: ReactNode | undefined
  /** The default, shown while the list is not set. */
  def?: string[] | undefined
  placeholder?: string | undefined
  /** Split pasted text on commas too. */
  commas?: boolean | undefined
  /** How a new item is written, e.g. ports as numbers. */
  coerce?: ((item: string) => unknown) | undefined
}) {
  const { value, set } = useSetting(path)
  const locked = useLocked()
  const problems = useProblems(path)
  const items = useMemo(() => itemsOf(value), [value])
  const texts = useMemo(() => items.map(({ text }) => text), [items])
  const save = (next: string[]) =>
    change(`修改「${label}」`, (doc) => writeListAt(doc, path, coerce ? next.map(coerce) : next))
  return (
    <Row
      stacked
      path={path}
      label={label}
      hint={hint}
      onReset={!locked && set && def ? () => commit(path, undefined, `${label}：恢复默认`) : null}
    >
      <ListEditor
        items={texts}
        onChange={save}
        fallback={set ? undefined : def}
        placeholder={placeholder}
        problemsAt={(i) => problems.filter((d) => d.path[path.length] === items[i]?.at)}
        commas={commas}
        disabled={locked}
      />
    </Row>
  )
}

/** Key → value(s) settings: nameserver-policy, hosts. */
export function MapRow({
  path,
  label,
  hint,
  keyPlaceholder,
  valuePlaceholder,
}: {
  path: Path
  label: string
  hint?: ReactNode | undefined
  keyPlaceholder: string
  valuePlaceholder: string
}) {
  const doc = useDoc()
  const problems = useProblems(path)
  const locked = useLocked()
  const id = path.join('\u0000')
  const entries = useMemo<MapEntry[]>(() => {
    const map = mapAt(doc, path)
    if (!map) return []
    return map.items.map((p) => ({ key: keyOf(p.key), values: asList(plainOf(p.value)) }))
    // Keyed by the path's contents, so callers can pass a fresh array each render.
  }, [doc, id])

  const inMap = (what: string, fn: (map: YAMLMap, doc: Doc) => void) =>
    change(what, (d) => {
      const map = mapAt(d, path)
      if (map) fn(map, d)
    })

  return (
    <Row stacked path={path} label={label} hint={hint}>
      <MapEditor
        entries={entries}
        disabled={locked}
        keyPlaceholder={keyPlaceholder}
        valuePlaceholder={valuePlaceholder}
        problemsAt={(key) => problems.filter((d) => d.path[path.length] === key)}
        onRename={(from, to) => inMap(`修改「${label}」`, (map) => renameKey(map, from, to))}
        onSet={(key, values) =>
          inMap(`修改「${label}」`, (map, d) => writeEntry(d, map, key, values))
        }
        onRemove={(key) => change(`删除${label}`, (d) => writeAt(d, [...path, key], undefined))}
        onMove={(from, to) => inMap(`调整${label}顺序`, (map) => move(map.items, from, to))}
        onAdd={(key, values) =>
          change(`添加${label}`, (d) => writeEntry(d, ensureMapAt(d, path), key, values))
        }
      />
    </Row>
  )
}
