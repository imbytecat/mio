import { cn } from '@/lib/utils'

import type { GroupInfo } from './helpers'

const GROUP_TYPE: Record<string, string> = {
  select: '手动选择',
  'url-test': '自动测速',
  fallback: '故障转移',
  'load-balance': '负载均衡',
}

/**
 * Which groups take in a subscription (`use`) or a node (`proxies`). Groups
 * with include-all take everything by themselves and are shown as such.
 */
export function GroupChecklist({
  groups,
  value,
  onChange,
  mode,
}: {
  groups: GroupInfo[]
  value: string[]
  onChange: (value: string[]) => void
  mode: 'use' | 'proxies'
}) {
  if (groups.length === 0) {
    return (
      <p className="rounded-lg border border-dashed px-3 py-2.5 text-sm text-muted-foreground">
        还没有策略组。保存后到策略组页新建一个，再把它加进去。
      </p>
    )
  }
  return (
    <div className="grid max-h-60 gap-px overflow-y-auto rounded-lg border p-1">
      {groups.map((g) => {
        const auto = mode === 'use' ? g.allProviders : g.allProxies
        const checked = auto || value.includes(g.name)
        return (
          <label
            key={g.name}
            className={cn(
              'flex min-w-0 items-center gap-2.5 rounded-md px-2 py-1.5 text-sm',
              auto ? 'text-muted-foreground' : 'cursor-pointer hover:bg-accent',
            )}
          >
            <input
              type="checkbox"
              className="size-4 shrink-0 accent-primary"
              checked={checked}
              disabled={auto}
              onChange={(e) =>
                onChange(e.target.checked ? [...value, g.name] : value.filter((n) => n !== g.name))
              }
            />
            <span className="truncate">{g.name}</span>
            <span className="ml-auto shrink-0 text-xs text-muted-foreground">
              {auto ? '自动包含全部' : (GROUP_TYPE[g.type] ?? g.type)}
            </span>
          </label>
        )
      })}
    </div>
  )
}
