import { Code } from '@connectrpc/connect'
import {
  useMutation,
  useMutationState,
  useQuery,
  type FetchQueryOptions,
  type UseQueryOptions,
} from '@tanstack/react-query'
import { toast } from 'sonner'

import { confirm } from '@/components/ui/confirm'
import { api, isCode } from '@/lib/api'
import { complain } from '@/lib/complain'
import { downloading, unavailable } from '@/lib/library'
import { queries, queryClient } from '@/lib/query'
import type { RuleSet, Source } from '@/lib/types'
import { firstFew } from '@/lib/utils'
import { refreshInspection } from '@/store/editor'

type Entry = Source | RuleSet
type Library = 'sources' | 'rulesets'

/** What shows the contents of something that profiles share. */
const CONTENTS = { sources: 'preview-source', rulesets: 'ruleset-preview', geo: 'geosite' }

/** Has all that depends on it asked for again, once, even when several kinds changed. */
export function libraryChanged(...changed: (keyof typeof CONTENTS)[]) {
  for (const key of [...changed, 'profiles', 'compiled', 'resolve', 'inspect'])
    void queryClient.invalidateQueries({ queryKey: [key] })
  // The form that something was just added in is still there, and has it without
  // an ID. Asking for that again would have Mio download it again.
  for (const key of changed)
    void queryClient.invalidateQueries({
      queryKey: [CONTENTS[key]],
      predicate: ({ queryKey }) => queryKey[1] !== '',
    })
  void refreshInspection()
}

/**
 * Saves an entry someone may have changed elsewhere since it was opened: over
 * how it is now, when `may` agrees, which asks unless something else is given.
 * Resolves to null when it does not.
 */
export async function saveEntry<T extends Entry>(
  list: FetchQueryOptions<T[], Error, T[], string[]>,
  entry: T,
  write: (now: T) => Promise<T>,
  may: () => Promise<boolean> = () =>
    confirm({
      title: `“${entry.name}”已在其他地方修改`,
      description: '继续保存会覆盖那里的修改。要查看最新内容，请取消后重新打开。',
      confirm: '覆盖保存',
      destructive: true,
    }),
): Promise<T | null> {
  for (let now = entry; ;) {
    try {
      return await write(now)
    } catch (err) {
      if (!isCode(err, Code.Aborted)) throw err
      const entries = await queryClient.fetchQuery({ ...list, staleTime: 0 })
      const latest = entries.find((e) => e.id === entry.id)
      if (!latest) throw err
      if (!(await may())) return null
      now = latest
    }
  }
}

/** One of the libraries, and what can be done with its entries. */
function useLibrary<T extends Entry>(
  key: Library,
  list: UseQueryOptions<T[], Error, T[], string[]>,
  update: (id: string) => Promise<T>,
  destroy: (id: string) => Promise<unknown>,
) {
  const label = key === 'sources' ? '订阅' : '规则集'
  const library = useQuery({
    ...list,
    staleTime: 0,
    refetchInterval: (q) =>
      q.state.data?.some((entry) => downloading(entry.state)) ? 1500 : 15_000,
  })
  const mutationKey = ['refresh', key]
  const refresh = useMutation({
    mutationKey,
    mutationFn: (ids: string[]) => Promise.all(ids.map((id) => update(id))),
    onSuccess: (updated) => {
      const byID = new Map(updated.map((entry) => [entry.id, entry]))
      queryClient.setQueryData<T[]>(list.queryKey, (old) =>
        old?.map((entry) => byID.get(entry.id) ?? entry),
      )
      const failed = updated.filter(({ state }) => unavailable(state) || state.status === 'stale')
      if (failed.length) {
        const names = failed.map((s) => s.name)
        toast.error(`更新失败：${firstFew(names, '个')}`, { description: failed[0]!.state.error })
      } else {
        toast.success((updated.length === 1 ? '' : updated.length + ' 个') + label + '已更新')
      }
    },
    onError: (err) => complain(err),
    onSettled: () => libraryChanged(key),
  })
  // Each click is a request of its own, and several may be under way.
  const asked = useMutationState({
    filters: { mutationKey, status: 'pending' },
    select: (m) => m.state.variables as string[],
  }).flat()
  const refreshing = (entry: T) => downloading(entry.state) || asked.includes(entry.id)
  const remove = async (entry: T) => {
    const ok = await confirm({
      title: '删除' + (key === 'rulesets' ? '规则集' : '') + '“' + entry.name + '”？',
      description: '删除后无法恢复。',
      confirm: '删除',
      destructive: true,
    })
    if (!ok) return
    try {
      await destroy(entry.id)
      libraryChanged(key)
      toast.success('已删除“' + entry.name + '”')
    } catch (err) {
      complain(err)
    }
  }
  return { library, refresh, refreshing, remove }
}

export const useSources = () =>
  useLibrary('sources', queries.sources, api.refreshSource, api.deleteSource)

export const useRuleSets = () =>
  useLibrary('rulesets', queries.ruleSets, api.refreshRuleSet, api.deleteRuleSet)
