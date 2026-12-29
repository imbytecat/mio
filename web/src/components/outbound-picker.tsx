import { CheckIcon, ChevronsUpDownIcon, ServerIcon, ShieldIcon, WaypointsIcon } from 'lucide-react'
import { useState, type ReactNode } from 'react'

import { Button } from '@/components/ui/button'
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from '@/components/ui/command'
import { useField } from '@/components/ui/field'
import { fieldLook } from '@/components/ui/input'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/menu'
import { Off } from '@/components/ui/misc'
import { BUILTINS } from '@/lib/config'
import { cn } from '@/lib/utils'
import { useOutboundNames } from '@/store/editor'

/** What the outbounds do that Mihomo has itself. */
export const BUILTIN_HINT = new Map([
  ['DIRECT', '直连'],
  ['REJECT', '拒绝'],
  ['REJECT-DROP', '静默丢弃'],
  ['PASS', '跳过，继续匹配'],
  ['PASS-RULE', '子规则内跳过'],
  ['COMPATIBLE', '与 DIRECT 相同'],
])

/** Those that few have a use for: offered to nobody, and kept where they are. */
const UNUSUAL = new Set(['PASS-RULE', 'COMPATIBLE'])

type Kind = 'groups' | 'builtins' | 'proxies'

/** Searchable picker for a rule target or group member. */
export function OutboundPicker({
  value = '',
  onChange,
  onSelectMany,
  exclude = [],
  only,
  rule = false,
  include = ['groups', 'builtins', 'proxies'],
  placeholder = '选择出口',
  clearable = false,
  className,
  trigger,
  align = 'start',
  open: openProp,
  onOpenChange,
  'aria-label': label,
}: {
  exclude?: string[]
  /** The names there are to pick from; all outbounds when not given. */
  only?: string[] | undefined
  /** It is for a rule, which cannot name an outbound with a comma in its name. */
  rule?: boolean
  include?: Kind[]
  /** What is said while nothing is picked. */
  placeholder?: string
  /** Offers to pick nothing, which is ''. */
  clearable?: boolean
  className?: string
  /** Custom trigger element; defaults to a select-like button. */
  trigger?: ReactNode
  align?: 'start' | 'end' | 'center'
  /** Controls the list from outside, e.g. to open it right after another choice. */
  open?: boolean
  onOpenChange?: (open: boolean) => void
  /** Unless a field around it says what it is for. */
  'aria-label'?: string
} & (
  | { value: string; onChange: (name: string) => void; onSelectMany?: never }
  | { value?: never; onChange?: never; onSelectMany: (names: string[]) => void }
)) {
  const [selected, setSelected] = useState<string[]>([])
  const [openState, setOpenState] = useState(false)
  const open = openProp ?? openState
  const setOpen = (next: boolean) => {
    if (!next) setSelected([])
    setOpenState(next)
    onOpenChange?.(next)
  }
  const field = useField()
  const { groups, proxies, off } = useOutboundNames()
  const stopped = off.get(value)
  const pick = (name: string) => {
    if (onSelectMany) {
      setSelected((prev) =>
        prev.includes(name) ? prev.filter((n) => n !== name) : [...prev, name],
      )
      return
    }
    onChange(name)
    setOpen(false)
  }
  const builtins = BUILTINS.filter((name) => name === value || !UNUSUAL.has(name))
  const all: { key: Kind; title: string; icon: ReactNode; names: string[] }[] = [
    { key: 'builtins', title: '内置', icon: <ShieldIcon />, names: builtins },
    { key: 'groups', title: '策略组', icon: <WaypointsIcon />, names: groups },
    { key: 'proxies', title: '节点', icon: <ServerIcon />, names: proxies },
  ]
  const sections = all
    .filter((s) => include.includes(s.key))
    .map((s) => ({
      ...s,
      names: s.names.filter((n) => !exclude.includes(n) && (!only || only.includes(n))),
    }))
    .filter((s) => s.names.length > 0)
  // The list opens at what is picked, or at the first group: few want what is above it.
  const from = sections.find((s) => s.names.includes(value))
  const [first] = sections.find((s) => s.key === 'groups')?.names ?? []
  const at = from ? `${from.key}:${value}` : clearable || !first ? '' : `groups:${first}`
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        {trigger ?? (
          <button
            {...field}
            type="button"
            role="combobox"
            aria-label={label}
            className={cn(fieldLook, 'flex h-9 items-center justify-between gap-2', className)}
          >
            <span className="flex min-w-0 items-center gap-1.5">
              <span className={cn('truncate', (!value || stopped) && 'text-muted-foreground')}>
                {value || placeholder}
              </span>
              {stopped && <Off>{stopped}</Off>}
            </span>
            <ChevronsUpDownIcon className="size-4 shrink-0 opacity-50" />
          </button>
        )}
      </PopoverTrigger>
      <PopoverContent
        className={cn(
          'w-64 max-w-[calc(100vw-2rem)] p-0',
          !trigger && 'min-w-(--radix-popover-trigger-width)',
          onSelectMany && 'w-80',
        )}
        align={align}
        aria-label={placeholder}
      >
        <Command label="搜索出口" defaultValue={at.trim()}>
          <CommandInput placeholder="搜索…" />
          <CommandList className={onSelectMany ? 'max-h-[min(40dvh,20rem)]' : undefined}>
            <CommandEmpty>没有匹配的出口</CommandEmpty>
            {clearable && (
              <CommandGroup>
                <CommandItem value="none" keywords={[placeholder]} onSelect={() => pick('')}>
                  <span className="truncate">{placeholder}</span>
                  {!value && <CheckIcon className="ml-auto !text-primary" />}
                </CommandItem>
              </CommandGroup>
            )}
            {sections.map((s) => (
              <CommandGroup key={s.key} heading={s.title}>
                {s.names.map((name) => (
                  <CommandItem
                    key={`${s.key}:${name}`}
                    value={`${s.key}:${name}`}
                    keywords={[name, BUILTIN_HINT.get(name) ?? '']}
                    disabled={rule && name.includes(',')}
                    onSelect={() => pick(name)}
                  >
                    {onSelectMany ? (
                      <span
                        className={cn(
                          'grid size-4 shrink-0 place-items-center rounded border',
                          selected.includes(name) && 'border-brand bg-brand text-brand-foreground',
                        )}
                      >
                        {selected.includes(name) && <CheckIcon className="size-3" />}
                      </span>
                    ) : (
                      s.icon
                    )}
                    <span className="mr-auto truncate">{name}</span>
                    {(s.key === 'builtins' || (rule && name.includes(','))) && (
                      <span className="shrink-0 text-xs text-muted-foreground">
                        {BUILTIN_HINT.get(name) ?? '含逗号，规则不能引用'}
                      </span>
                    )}
                    {name === value && <CheckIcon className="!text-primary" />}
                  </CommandItem>
                ))}
              </CommandGroup>
            ))}
          </CommandList>
        </Command>
        {onSelectMany && (
          <div className="flex items-center justify-between gap-2 border-t p-2">
            <Button size="sm" variant="ghost" onClick={() => setOpen(false)}>
              取消
            </Button>
            <Button
              size="sm"
              disabled={!selected.length}
              onClick={() => {
                onSelectMany(selected)
                setOpen(false)
              }}
            >
              添加成员{selected.length ? ' · ' + selected.length : ''}
            </Button>
          </div>
        )}
      </PopoverContent>
    </Popover>
  )
}
