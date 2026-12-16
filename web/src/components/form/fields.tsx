import {
  AlertCircleIcon,
  AlertTriangleIcon,
  ChevronRightIcon,
  EyeIcon,
  EyeOffIcon,
  InfoIcon,
  RotateCcwIcon,
} from 'lucide-react'
import { Collapsible } from 'radix-ui'
import { useEffect, useId, useMemo, useRef, useState, type ReactNode } from 'react'
import { Link } from 'wouter'
import type { YAMLMap } from 'yaml'

import { NativeSetting } from '@/components/distribution/format-label'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Segmented, Select, Switch, Tooltip, type Option } from '@/components/ui/menu'
import { cn } from '@/lib/utils'
import { keyOf, move, renameKey, type Doc } from '@/lib/yaml'
import { useDoc, useSyntaxError } from '@/store/editor'

import { ListEditor, MapEditor, type MapEntry } from './editors'
import {
  asBool,
  asList,
  asString,
  change,
  commit,
  ensureMapAt,
  mapAt,
  plainOf,
  useLocked,
  useSetting,
  writeAt,
  writeEntry,
  writeListAt,
  type Path,
} from './model'

const last = (path: Path) => path[path.length - 1] ?? ''

/** "启用 TUN", "启用域名嗅探": a space only next to Latin text. */
export function phrase(verb: string, noun: string): string {
  return /^[\w-]/.test(noun) ? `${verb} ${noun}` : `${verb}${noun}`
}

// Layout ----------------------------------------------------------------------

export function FormPage({ children }: { children: ReactNode }) {
  return <div className="mx-auto max-w-4xl space-y-5 px-4 py-4 pb-16 md:px-6">{children}</div>
}

/** Shown while the YAML does not parse: forms are read-only until it is fixed. */
export function SyntaxBanner() {
  const error = useSyntaxError()
  if (!error) return null
  return (
    <div className="flex items-center gap-2 rounded-lg border border-destructive/30 bg-destructive/5 px-3 py-2 text-sm">
      <AlertCircleIcon className="size-4 shrink-0 text-destructive" />
      <span className="min-w-0 flex-1 truncate">YAML 语法错误，修复前仅可查看：{error}</span>
      <Button asChild size="xs" variant="outline">
        <Link href="/yaml">修复 YAML</Link>
      </Button>
    </div>
  )
}

export function Notice({
  children,
  action,
  tone = 'warning',
  className,
}: {
  children: ReactNode
  action?: ReactNode | undefined
  tone?: 'warning' | 'danger' | 'info' | undefined
  className?: string | undefined
}) {
  const Icon = tone === 'info' ? InfoIcon : AlertTriangleIcon
  return (
    <div
      className={cn(
        'flex items-start gap-2 rounded-lg px-3 py-2 text-xs leading-relaxed',
        tone === 'warning' && 'tone tone-amber',
        tone === 'danger' && 'tone tone-red',
        tone === 'info' && 'bg-muted text-muted-foreground',
        className,
      )}
    >
      <Icon className="mt-0.5 size-3.5 shrink-0" />
      <div className="min-w-0 flex-1">{children}</div>
      {action && <div className="-my-0.5 shrink-0">{action}</div>}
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

// Sections remember being folded, per browser.
const FOLD_KEY = 'mio-form-sections'

function readFolds(): Record<string, boolean> {
  try {
    const v: unknown = JSON.parse(localStorage.getItem(FOLD_KEY) ?? '{}')
    return v && typeof v === 'object' ? (v as Record<string, boolean>) : {}
  } catch {
    return {}
  }
}

function useOpen(id: string, initial: boolean) {
  const [open, setOpen] = useState(() => readFolds()[id] ?? initial)
  const update = (next: boolean) => {
    setOpen(next)
    const all = readFolds()
    if (next === initial) delete all[id]
    else all[id] = next
    try {
      localStorage.setItem(FOLD_KEY, JSON.stringify(all))
    } catch {
      // Storage may be unavailable; folding still works for this visit.
    }
  }
  return [open, update] as const
}

export interface Enable {
  /** The block's own switch, e.g. ['tun', 'enable']. */
  path: Path
  def: boolean
  /** What it turns on, for undo: "TUN", "域名嗅探". */
  label: string
}

/** A settings card: a title that folds it, an optional on/off switch, then rows. */
export function Section({
  id,
  title,
  description,
  enable,
  defaultOpen = true,
  setting,
  children,
}: {
  id: string
  title: ReactNode
  description?: ReactNode | undefined
  enable?: Enable | undefined
  defaultOpen?: boolean | undefined
  setting?: string
  children: ReactNode
}) {
  const [open, setOpen] = useOpen(id, defaultOpen)
  return (
    <Collapsible.Root open={open} onOpenChange={setOpen} asChild>
      <section className="rounded-xl border bg-card text-card-foreground shadow-xs">
        <div className="flex items-center gap-3 py-3 pr-4 pl-3">
          <Collapsible.Trigger className="group/fold flex min-w-0 flex-1 items-center gap-2 rounded-md py-0.5 text-left outline-none focus-visible:ring-2 focus-visible:ring-ring/40">
            <ChevronRightIcon className="size-4 shrink-0 text-muted-foreground/70 transition-transform duration-200 group-data-[state=open]/fold:rotate-90" />
            <span className="min-w-0">
              <span className="flex flex-wrap items-center gap-x-2 text-sm font-semibold tracking-tight">
                {title}
                {setting && <NativeSetting path={setting} />}
              </span>
              {description && (
                <span className="block text-xs leading-relaxed text-muted-foreground">
                  {description}
                </span>
              )}
            </span>
          </Collapsible.Trigger>
          {enable && <EnableSwitch {...enable} />}
        </div>
        <Collapsible.Content className="overflow-hidden data-[state=closed]:animate-collapsible-up data-[state=open]:animate-collapsible-down">
          <div className="divide-y border-t">
            {enable && <OffNote {...enable} />}
            {children}
          </div>
        </Collapsible.Content>
      </section>
    </Collapsible.Root>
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

/**
 * One setting: label and a one-line hint on the left, the control on the
 * right. Stacked rows put a wide control (a list) under the label.
 */
export function Row({
  label,
  hint,
  yamlKey,
  setting,
  htmlFor,
  stacked = false,
  inline = false,
  onReset,
  error,
  below,
  children,
}: {
  label: ReactNode
  hint?: ReactNode | undefined
  /** The key as written in YAML, shown on hover for those who know it. */
  yamlKey?: string | undefined
  setting?: string
  htmlFor?: string | undefined
  stacked?: boolean | undefined
  /** A small control (a switch) that stays beside the label on phones too. */
  inline?: boolean | undefined
  /** Shown when the key is set: removes it so Mihomo's default applies. */
  onReset?: (() => void) | null | undefined
  /** A value that could not be saved, in place of the hint. */
  error?: string | null | undefined
  /** Under the row: a warning, or controls that belong to it. */
  below?: ReactNode | undefined
  children?: ReactNode | undefined
}) {
  const name = typeof label === 'string' ? label : (yamlKey ?? '')
  const Label = htmlFor ? 'label' : 'span'
  return (
    <div className="group/row px-4 py-3">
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
            {setting && <NativeSetting path={setting} />}
            {yamlKey && (
              <code className="hidden truncate font-mono text-[11px] text-muted-foreground/70 opacity-0 transition-opacity group-hover/row:opacity-100 sm:inline">
                {yamlKey}
              </code>
            )}
            {stacked && onReset && (
              <span className="ml-auto">
                <ResetButton onClick={onReset} label={name} />
              </span>
            )}
          </div>
          {error ? (
            <p className="mt-0.5 text-xs leading-relaxed text-destructive">{error}</p>
          ) : (
            hint && <p className="mt-0.5 text-xs leading-relaxed text-muted-foreground">{hint}</p>
          )}
        </div>
        {stacked
          ? children
          : children && (
              <div className="flex shrink-0 items-center gap-1 sm:justify-end">
                {onReset && <ResetButton onClick={onReset} label={name} />}
                {children}
              </div>
            )}
      </div>
      {below && <div className="mt-2.5">{below}</div>}
    </div>
  )
}

export function SwitchRow({
  path,
  label,
  hint,
  def,
  notice,
}: {
  path: Path
  label: string
  hint?: ReactNode | undefined
  def: boolean
  notice?: ReactNode | undefined
}) {
  const { value, set } = useSetting(path)
  const locked = useLocked()
  const id = useId()
  const checked = asBool(value) ?? def
  return (
    <Row
      label={label}
      hint={hint}
      htmlFor={id}
      inline
      yamlKey={last(path)}
      setting={path.join('.')}
      below={notice}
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
        onCheckedChange={(v) => commit(path, v, `${label}：${v ? '开' : '关'}`)}
      />
    </Row>
  )
}

/**
 * A text field that saves on Enter or when it loses focus, never per
 * keystroke. Escape puts the saved value back.
 */
export function CommitInput({
  id,
  value,
  onCommit,
  onRevert,
  placeholder,
  secret = false,
  numeric = false,
  mono = true,
  disabled,
  className,
  'aria-label': ariaLabel,
}: {
  id?: string | undefined
  value: string
  /** False keeps the draft in the field, e.g. when it is not valid. */
  onCommit: (v: string) => boolean | void
  onRevert?: (() => void) | undefined
  placeholder?: string | undefined
  secret?: boolean | undefined
  numeric?: boolean | undefined
  mono?: boolean | undefined
  disabled?: boolean | undefined
  className?: string | undefined
  'aria-label'?: string | undefined
}) {
  const [draft, setDraft] = useState(value)
  const [reveal, setReveal] = useState(false)
  const focused = useRef(false)
  const cancelled = useRef(false)
  useEffect(() => {
    if (!focused.current) setDraft(value)
  }, [value])

  const save = () => {
    const v = draft.trim()
    if (v === value) {
      setDraft(value)
      onRevert?.()
      return
    }
    if (onCommit(v) !== false) setDraft(v)
  }

  return (
    <div className={cn('relative w-full', className)}>
      <Input
        id={id}
        value={draft}
        disabled={disabled}
        placeholder={placeholder}
        aria-label={ariaLabel}
        type={secret && !reveal ? 'password' : 'text'}
        inputMode={numeric ? 'numeric' : undefined}
        // Keep password managers from filling in or saving the secret.
        autoComplete={secret ? 'new-password' : 'off'}
        data-1p-ignore={secret || undefined}
        data-lpignore={secret ? 'true' : undefined}
        onChange={(e) => setDraft(e.target.value)}
        onFocus={() => {
          focused.current = true
        }}
        onBlur={() => {
          focused.current = false
          if (cancelled.current) {
            cancelled.current = false
            setDraft(value)
            onRevert?.()
            return
          }
          save()
        }}
        onKeyDown={(e) => {
          if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
            e.preventDefault()
            save()
          } else if (e.key === 'Escape') {
            e.preventDefault()
            cancelled.current = true
            e.currentTarget.blur()
          }
        }}
        className={cn(
          'h-8 text-[13px] placeholder:text-muted-foreground/60',
          mono && 'font-mono text-[12.5px]',
          secret && 'pr-8',
        )}
      />
      {secret && (
        <button
          type="button"
          onClick={() => setReveal((r) => !r)}
          aria-label={reveal ? '隐藏' : '显示'}
          className="absolute inset-y-0 right-0 flex w-8 items-center justify-center text-muted-foreground outline-none hover:text-foreground focus-visible:text-foreground"
        >
          {reveal ? <EyeOffIcon className="size-3.5" /> : <EyeIcon className="size-3.5" />}
        </button>
      )}
    </div>
  )
}

export function TextRow({
  path,
  label,
  hint,
  placeholder,
  number,
  secret = false,
  mono = true,
  warn,
  wide = false,
  aside,
}: {
  path: Path
  label: string
  hint?: ReactNode | undefined
  /** Usually Mihomo's default, shown while the key is not set. */
  placeholder?: string | undefined
  /** Whole numbers in a range. */
  number?: { min: number; max?: number } | undefined
  secret?: boolean | undefined
  mono?: boolean | undefined
  /** A problem with the saved value; the value is kept. */
  warn?: ((value: string) => string | null) | undefined
  wide?: boolean | undefined
  /** Next to the field, e.g. a generate button. */
  aside?: ReactNode | undefined
}) {
  const { value } = useSetting(path)
  const locked = useLocked()
  const id = useId()
  const current = asString(value)
  const [error, setError] = useState<string | null>(null)
  useEffect(() => setError(null), [current])

  const save = (raw: string): boolean => {
    if (raw === '') {
      setError(null)
      commit(path, undefined, `${label}：清除`)
      return true
    }
    let v: string | number = raw
    if (number) {
      const { min, max } = number
      if (!/^\d+$/.test(raw)) {
        setError('请输入整数')
        return false
      }
      const n = Number(raw)
      if (n < min || (max !== undefined && n > max)) {
        setError(max === undefined ? `不能小于 ${min}` : `范围 ${min}–${max}`)
        return false
      }
      v = n
    }
    setError(null)
    commit(path, v, `修改${label}`)
    return true
  }

  const problem = current && warn ? warn(current) : null
  return (
    <Row
      label={label}
      hint={hint}
      htmlFor={id}
      yamlKey={last(path)}
      setting={path.join('.')}
      error={error}
      below={problem && <Notice>{problem}</Notice>}
    >
      <div className={cn('flex w-full items-center gap-1.5', wide ? 'sm:w-80' : 'sm:w-60')}>
        <CommitInput
          id={id}
          value={current}
          onCommit={save}
          onRevert={() => setError(null)}
          placeholder={placeholder}
          numeric={Boolean(number)}
          secret={secret}
          mono={mono}
          disabled={locked}
        />
        {aside}
      </div>
    </Row>
  )
}

function textOf(label: ReactNode, fallback: string): string {
  return typeof label === 'string' ? label : fallback
}

export function ChoiceRow<V extends string>({
  path,
  label,
  hint,
  def,
  options,
  segmented = false,
  aliases,
  notice,
}: {
  path: Path
  label: string
  hint?: (ReactNode | ((value: V) => ReactNode)) | undefined
  def: V
  options: Option<V>[]
  /** Other spellings Mihomo accepts, lower case: { memc: 'memconservative' }. */
  aliases?: Record<string, V> | undefined
  /** Side by side buttons instead of a menu, for two to four short options. */
  segmented?: boolean | undefined
  notice?: ReactNode | undefined
}) {
  const { value, set } = useSetting(path)
  const locked = useLocked()
  const id = useId()
  const raw = asString(value)
  // Mihomo reads these case-insensitively: "gVisor" is "gvisor".
  const lower = raw.toLowerCase()
  const match =
    options.find((o) => o.value.toLowerCase() === lower) ??
    options.find((o) => o.value === aliases?.[lower])
  const unknown = raw !== '' && !match
  const current = match?.value ?? def

  const write = (v: V) => {
    const o = options.find((x) => x.value === v)
    commit(path, v, `${label}：${textOf(o?.label, v)}`)
  }
  const reset =
    !locked && set && (unknown || current !== def)
      ? () => commit(path, undefined, `${label}：恢复默认`)
      : null
  const shown = typeof hint === 'function' ? hint(current) : hint
  const warning = unknown ? (
    <Notice>
      当前值 <code className="font-mono">{raw}</code> 不是 Mihomo 支持的选项，请修改后再加载配置。
    </Notice>
  ) : (
    notice
  )

  return (
    <Row
      label={label}
      hint={shown}
      htmlFor={segmented ? undefined : id}
      yamlKey={last(path)}
      setting={path.join('.')}
      onReset={reset}
      below={warning}
    >
      {segmented ? (
        <fieldset disabled={locked} className="contents">
          <Segmented
            value={unknown ? ('' as V) : current}
            onChange={write}
            options={options}
            className={cn(locked && 'opacity-50')}
          />
        </fieldset>
      ) : (
        <Select
          id={id}
          value={unknown ? '' : current}
          placeholder={raw}
          onChange={write}
          disabled={locked}
          size="sm"
          className="w-full sm:w-60"
          options={options.map((o) =>
            o.value === def ? { ...o, hint: o.hint ? <>{o.hint} · 默认</> : '默认' } : o,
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
  validate,
  commas = true,
  coerce,
  mono = true,
  notice,
}: {
  path: Path
  label: string
  hint?: ReactNode | undefined
  /** Mihomo's default, shown while the list is not set. */
  def?: string[] | undefined
  placeholder?: string | undefined
  validate?: ((item: string) => string | null) | undefined
  /** Split pasted text on commas too. */
  commas?: boolean | undefined
  /** How a new item is written, e.g. ports as numbers. */
  coerce?: ((item: string) => unknown) | undefined
  mono?: boolean | undefined
  notice?: ReactNode | undefined
}) {
  const { value, set } = useSetting(path)
  const locked = useLocked()
  const items = useMemo(() => asList(value), [value])
  const save = (next: string[]) =>
    change(`修改${label}`, (doc) => writeListAt(doc, path, coerce ? next.map(coerce) : next))
  return (
    <Row
      stacked
      label={label}
      hint={hint}
      yamlKey={last(path)}
      setting={path.join('.')}
      below={notice}
      onReset={!locked && set && def ? () => commit(path, undefined, `${label}：恢复默认`) : null}
    >
      <ListEditor
        items={items}
        onChange={save}
        fallback={set ? undefined : def}
        placeholder={placeholder}
        validate={validate}
        commas={commas}
        mono={mono}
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
  validateValue,
  notice,
}: {
  path: Path
  label: string
  hint?: ReactNode | undefined
  keyPlaceholder: string
  valuePlaceholder: string
  validateValue?: ((v: string) => string | null) | undefined
  notice?: ReactNode | undefined
}) {
  const doc = useDoc()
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
    <Row
      stacked
      label={label}
      hint={hint}
      yamlKey={last(path)}
      setting={path.join('.')}
      below={notice}
    >
      <MapEditor
        entries={entries}
        disabled={locked}
        keyPlaceholder={keyPlaceholder}
        valuePlaceholder={valuePlaceholder}
        validateValue={validateValue}
        onRename={(from, to) => inMap(`修改${label}`, (map) => renameKey(map, from, to))}
        onSet={(key, values) => inMap(`修改${label}`, (map, d) => writeEntry(d, map, key, values))}
        onRemove={(key) => change(`删除${label}`, (d) => writeAt(d, [...path, key], undefined))}
        onMove={(from, to) => inMap(`调整${label}顺序`, (map) => move(map.items, from, to))}
        onAdd={(key, values) =>
          change(`添加${label}`, (d) => writeEntry(d, ensureMapAt(d, path), key, values))
        }
      />
    </Row>
  )
}
