import { useMutation, useQuery } from '@tanstack/react-query'
import { toast } from 'sonner'

import { confirm } from '@/components/ui/confirm'
import { errorMessage } from '@/lib/api'
import { queryClient } from '@/lib/query'
import type { RuleSet, Source } from '@/lib/types'
import { refreshInspection } from '@/store/editor'

type Entry = Source | RuleSet
type Library = 'sources' | 'rulesets'

/** Refresh derived views once, even when importing both kinds of resource. */
export function libraryChanged(...libraries: Library[]) {
  const keys = [...libraries, 'compiled', 'resolve', 'inspect', 'inspect-live', 'refine']
  if (libraries.includes('sources')) keys.push('preview-source')
  if (libraries.includes('rulesets')) keys.push('ruleset-preview')
  for (const key of keys) void queryClient.invalidateQueries({ queryKey: [key] })
  void refreshInspection()
}

function downloading(item: Entry) {
  return item.state.status === 'pending' || Boolean(item.state.refreshing)
}

/** Shared operations for the two global resource lists. */
export function useLibrary<T extends Entry>(
  key: Library,
  load: () => Promise<T[]>,
  update: (id: string) => Promise<T>,
  destroy: (id: string) => Promise<unknown>,
) {
  const label = key === 'sources' ? '订阅' : '规则集'
  const library = useQuery({
    queryKey: [key],
    queryFn: load,
    staleTime: 0,
    refetchInterval: (q) => (q.state.data?.some(downloading) ? 1500 : false),
  })
  const refresh = useMutation({
    mutationFn: (ids: string[]) => Promise.all(ids.map((id) => update(id))),
    onSuccess: (updated) => {
      const byID = new Map(updated.map((entry) => [entry.id, entry]))
      queryClient.setQueryData<T[]>([key], (old) =>
        old?.map((entry) => byID.get(entry.id) ?? entry),
      )
      const failed = updated.filter((s) => s.state.status === 'error' || s.state.status === 'stale')
      if (failed.length) {
        toast.error('更新失败：' + failed.map((s) => s.name).join('、'), {
          description: failed[0]!.state.error,
        })
      } else {
        toast.success((updated.length === 1 ? '' : updated.length + ' 个') + label + '已更新')
      }
    },
    onError: (err) => toast.error(errorMessage(err)),
    onSettled: () => libraryChanged(key),
  })
  const refreshing = (entry: T) =>
    downloading(entry) || (refresh.isPending && refresh.variables.includes(entry.id))
  const remove = async (entry: T) => {
    const ok = await confirm({
      title: '删除' + (key === 'rulesets' ? '规则集' : '') + '「' + entry.name + '」？',
      description: '删除后无法恢复。',
      confirm: '删除',
      destructive: true,
    })
    if (!ok) return
    try {
      await destroy(entry.id)
      libraryChanged(key)
      toast.success('已删除「' + entry.name + '」')
    } catch (err) {
      toast.error(errorMessage(err))
    }
  }
  return { library, refresh, refreshing, remove }
}
