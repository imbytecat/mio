import { useMutation, useQuery } from '@tanstack/react-query'
import { GaugeIcon } from 'lucide-react'
import { toast } from 'sonner'

import { kindOf, providersOf } from '@/components/library/model'
import { Select } from '@/components/ui/menu'
import { Card } from '@/components/ui/misc'
import { api, errorMessage } from '@/lib/api'
import { useDoc, useEditor } from '@/store/editor'

const AUTO = 'auto'
const ALL = '*'

/**
 * Which subscription's traffic and expiry clients show for the profile's
 * links. Only asked when there is more than one subscription to choose from.
 */
export function UsageChoice() {
  const doc = useDoc()
  const profileId = useEditor((s) => s.profileId) ?? ''
  const usage = useEditor((s) => s.usage)
  const library = useQuery({ queryKey: ['sources'], queryFn: api.sources })
  const save = useMutation({
    mutationFn: (next: string) => api.setUsage(profileId, next),
    onMutate: (next) => {
      const was = useEditor.getState().usage
      useEditor.setState({ usage: next })
      return was
    },
    onError: (err, _next, was) => {
      if (was !== undefined) useEditor.setState({ usage: was })
      toast.error(errorMessage(err))
    },
  })

  const names = providersOf(doc)
    .filter((p) => kindOf(p, library.data) === 'subscription')
    .map((p) => p.name)
  if (names.length < 2) return null
  const options = [
    { value: AUTO, label: '自动', hint: '第一个提供流量信息的订阅' },
    ...names.map((n) => ({ value: n, label: n })),
    { value: ALL, label: '全部订阅合计', hint: '流量相加，到期时间取最早的' },
  ]
  if (usage && usage !== ALL && !names.includes(usage))
    options.push({ value: usage, label: `${usage}（配置里已经没有，按自动处理）` })

  return (
    <Card className="flex flex-wrap items-center gap-x-4 gap-y-2 px-4 py-3">
      <GaugeIcon className="size-4 shrink-0 text-muted-foreground" />
      <div className="grid min-w-0 flex-1 gap-0.5">
        <span className="text-sm font-medium">客户端显示的流量和到期时间</span>
        <span className="text-xs text-muted-foreground">
          这份配置用了 {names.length}{' '}
          个订阅，客户端只能显示一份。修改后设备下次更新就生效，不需要发布。
        </span>
      </div>
      <Select
        size="sm"
        className="w-56"
        aria-label="客户端显示的流量和到期时间"
        value={usage || AUTO}
        onChange={(v) => save.mutate(v === AUTO ? '' : v)}
        options={options}
      />
    </Card>
  )
}
