import { CheckIcon, ChevronsUpDownIcon, ServerIcon, ShieldIcon, WaypointsIcon } from 'lucide-react'
import { useMemo, useState, type ReactNode } from 'react'

import { Button } from '@/components/ui/button'
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from '@/components/ui/command'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/menu'
import { cn } from '@/lib/utils'
import { BUILTINS } from '@/lib/yaml'
import { useOutboundNames } from '@/store/editor'

export interface Outbounds {
  groups: string[]
  proxies: string[]
  builtins: string[]
}

function useOutbounds(): Outbounds {
  const { groups, proxies } = useOutboundNames()
  return useMemo(
    () => ({ groups, proxies, builtins: BUILTINS.filter((b) => b !== 'COMPATIBLE') }),
    [groups, proxies],
  )
}

const BUILTIN_HINT: Record<string, string> = {
  DIRECT: '直连',
  REJECT: '拒绝',
  'REJECT-DROP': '静默丢弃',
  PASS: '跳过，继续匹配',
  COMPATIBLE: '兼容占位',
}

export function builtinHint(name: string): string | undefined {
  return BUILTIN_HINT[name]
}

/** Searchable picker for a rule target or group member. */
export function OutboundPicker({
  value = '',
  onChange,
  onSelectMany,
  exclude = [],
  include = ['groups', 'builtins', 'proxies'],
  placeholder = '选择出口',
  className,
  trigger,
  align = 'start',
  open: openProp,
  onOpenChange,
}: {
  exclude?: string[]
  include?: ('groups' | 'builtins' | 'proxies')[]
  placeholder?: string
  className?: string
  /** Custom trigger element; defaults to a select-like button. */
  trigger?: ReactNode
  align?: 'start' | 'end' | 'center'
  /** Controls the list from outside, e.g. to open it right after another choice. */
  open?: boolean
  onOpenChange?: (open: boolean) => void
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
  const outbounds = useOutbounds()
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
  const sections: {
    key: 'groups' | 'builtins' | 'proxies'
    title: string
    icon: ReactNode
    names: string[]
  }[] = [
    { key: 'groups', title: '策略组', icon: <WaypointsIcon />, names: outbounds.groups },
    { key: 'builtins', title: '内置', icon: <ShieldIcon />, names: outbounds.builtins },
    { key: 'proxies', title: '节点', icon: <ServerIcon />, names: outbounds.proxies },
  ]
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        {trigger ?? (
          <button
            type="button"
            className={cn(
              'flex h-9 w-full min-w-0 items-center justify-between gap-2 rounded-md border border-input bg-card px-2.5 text-sm shadow-xs outline-none focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/25',
              className,
            )}
          >
            <span className={cn('truncate', !value && 'text-muted-foreground')}>
              {value || placeholder}
            </span>
            <ChevronsUpDownIcon className="size-4 shrink-0 opacity-50" />
          </button>
        )}
      </PopoverTrigger>
      <PopoverContent
        className={cn('w-64 max-w-[calc(100vw-2rem)] p-0', onSelectMany && 'w-80')}
        align={align}
      >
        <Command>
          <CommandInput placeholder="搜索…" />
          <CommandList className={onSelectMany ? 'max-h-[min(40dvh,20rem)]' : undefined}>
            <CommandEmpty>未找到匹配的出口</CommandEmpty>
            {sections
              .filter((s) => include.includes(s.key))
              .map((s) => {
                const names = s.names.filter((n) => !exclude.includes(n))
                if (names.length === 0) return null
                return (
                  <CommandGroup key={s.key} heading={s.title}>
                    {names.map((name) => (
                      <CommandItem
                        key={`${s.key}:${name}`}
                        value={`${s.key}:${name}`}
                        keywords={[name]}
                        onSelect={() => pick(name)}
                      >
                        {onSelectMany ? (
                          <span
                            className={cn(
                              'grid size-4 shrink-0 place-items-center rounded border',
                              selected.includes(name) &&
                                'border-brand bg-brand text-brand-foreground',
                            )}
                          >
                            {selected.includes(name) && <CheckIcon className="size-3" />}
                          </span>
                        ) : (
                          s.icon
                        )}
                        <span className="truncate">{name}</span>
                        {s.key === 'builtins' && (
                          <span className="ml-auto text-xs text-muted-foreground">
                            {BUILTIN_HINT[name]}
                          </span>
                        )}
                        {name === value && <CheckIcon className="ml-auto !text-primary" />}
                      </CommandItem>
                    ))}
                  </CommandGroup>
                )
              })}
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
