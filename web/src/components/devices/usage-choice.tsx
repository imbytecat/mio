import { useMutation, useQuery } from '@tanstack/react-query'
import { GaugeIcon } from 'lucide-react'

import { providersOf } from '@/components/library/model'
import { Item, Items } from '@/components/ui/item'
import { Select } from '@/components/ui/menu'
import { api } from '@/lib/api'
import { complain } from '@/lib/complain'
import { isOff } from '@/lib/config'
import { SUM } from '@/lib/messages'
import { queries } from '@/lib/query'
import { useDoc, useEditor } from '@/store/editor'

/** What the panel shows, while the profile is the one it was chosen for. */
function show(profileId: string, usage: string) {
  if (useEditor.getState().profileId === profileId) useEditor.setState({ usage })
}

/**
 * Which subscription's traffic and expiry clients show for the profile. Only
 * asked when there is more than one subscription to choose from.
 */
export function UsageChoice() {
  const doc = useDoc()
  const profileId = useEditor((s) => s.profileId) ?? ''
  const usage = useEditor((s) => s.usage)
  const library = useQuery(queries.sources)
  const save = useMutation({
    mutationFn: ({ to }: { to: string; from: string }) => api.setUsage(profileId, to),
    onMutate: ({ to }) => show(profileId, to),
    onError: (err, { from }) => {
      show(profileId, from)
      complain(err)
    },
  })

  // A config may use one more than once.
  const providers = providersOf(doc)
  const used = new Set(providers.map((p) => p.id))
  const working = new Set(providers.filter((p) => !isOff(p.node)).map((p) => p.id))
  const subscriptions = (library.data ?? [])
    .filter((s) => used.has(s.id))
    // A script may get to know it on the way.
    .filter((s) => s.kind === 'subscription' || s.state.usage || s.id === usage)
    .map(({ id, name, disabled }) => ({ id, name, off: disabled || !working.has(id) }))
    // One that is switched off is not offered, and stays while it is the choice.
    .filter(({ id, off }) => !off || id === usage)
  if (subscriptions.length < 2) return null
  const options = [
    { value: '', label: '自动', hint: '首个提供流量信息的订阅' },
    ...subscriptions.map(({ id, name, off }) => ({
      value: id,
      label: off ? `${name}（已停用）` : name,
    })),
    { value: SUM, label: '全部订阅合计', hint: '汇总流量，采用最早的到期时间' },
  ]

  return (
    <Items>
      <Item
        icon={GaugeIcon}
        name="流量和到期时间"
        detail="客户端显示的订阅用量"
        stacked
        actions={
          <Select
            size="sm"
            className="w-full sm:w-48"
            aria-label="客户端显示的流量和到期时间"
            // One the config no longer uses counts as none.
            value={options.some((o) => o.value === usage) ? usage : ''}
            onChange={(to) => save.mutate({ to, from: usage })}
            options={options}
          />
        }
      />
    </Items>
  )
}
