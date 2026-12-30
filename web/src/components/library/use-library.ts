import { Code } from '@connectrpc/connect'
import { arrayMove } from '@dnd-kit/sortable'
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
import { alertOf, downloading, namesOfUsers, usersOf } from '@/lib/library'
import { queries, queryClient } from '@/lib/query'
import type { RuleSet, Source } from '@/lib/types'
import { useReorder } from '@/lib/use-reorder'
import { fetchProfile, refreshInspection, saveFirst, syncProfile, useEditor } from '@/store/editor'

type Entry = Source | RuleSet
type Library = 'sources' | 'rulesets'

/** What shows the contents of something that profiles share. */
const CONTENTS = { sources: 'preview-source', rulesets: 'ruleset-preview', geo: 'geosite' }

/** Has all that depends on it asked for again, once, even when several kinds changed. */
export function libraryChanged(...changed: (keyof typeof CONTENTS)[]) {
  for (const key of [...changed, 'profiles', 'compiled', 'shared', 'resolve', 'inspect'])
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
      title: `“${entry.name}”已在其他位置修改`,
      description: '继续保存将覆盖其他位置的修改。如需查看最新内容，请取消后重新打开。',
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

/**
 * Saves an entry under another ID. The server has the drafts call it by that: the one in the editor
 * has to be there before, and is loaded again.
 */
export async function savingID<T>(save: () => Promise<T>): Promise<T> {
  await saveFirst()
  const saved = await save()
  const { profileId } = useEditor.getState()
  // Should this fail, the page of the profile finds out by itself.
  if (profileId)
    await fetchProfile(profileId)
      .then(syncProfile)
      .catch(() => undefined)
  return saved
}

/** Whether it is the ID or the name of an entry that another one got meanwhile. */
export async function takenPart<T extends Entry>(
  list: FetchQueryOptions<T[], Error, T[], string[]>,
  id: string | undefined,
  key: string,
): Promise<'key' | 'name'> {
  const entries = await queryClient.fetchQuery({ ...list, staleTime: 0 }).catch(() => [])
  return entries.some((entry) => entry.id !== id && entry.key === key) ? 'key' : 'name'
}

/** Switches a source off for everyone who uses it, or on again. */
export async function switchSource(source: Source, off: boolean) {
  const { name } = source
  try {
    const now = await saveEntry(
      queries.sources,
      source,
      (now) => api.updateSource(now.id, now.rev, { ...now, disabled: off }),
      () => Promise.resolve(true),
    )
    libraryChanged('sources')
    toast.success(`已${off ? '停用' : '启用'}“${name}”`, {
      description: off && usersOf(source).length > 0 && `${namesOfUsers(source)}暂不使用其中的节点`,
      ...(off && { action: { label: '撤销', onClick: () => void switchSource(now!, false) } }),
    })
  } catch (err) {
    complain(err)
  }
}

/** One of the libraries, and what can be done with its entries. */
function useLibrary<T extends Entry>(
  key: Library,
  entries: UseQueryOptions<T[], Error, T[], string[]>,
  update: (id: string) => Promise<T>,
  destroy: (id: string) => Promise<unknown>,
  order: (ids: string[]) => Promise<unknown>,
) {
  const label = key === 'sources' ? '来源' : '规则集'
  const { reorder, inOrder } = useReorder([key], order)
  const library = useQuery({
    ...entries,
    staleTime: 0,
    refetchInterval: (q) =>
      q.state.data?.some((entry) => downloading(entry.state)) ? 1500 : 15_000,
  })
  const list = inOrder(library.data ?? [])
  /** Has some of the entries be put in another order, for a SortableList. */
  const sorting = (some: T[]) => ({
    ids: some.map(({ id }) => id),
    onMove: (from: number, to: number) => {
      const place = (at: number) => list.indexOf(some[at]!)
      reorder(arrayMove(list, place(from), place(to)).map(({ id }) => id))
    },
  })
  const mutationKey = ['refresh', key]
  const refresh = useMutation({
    mutationKey,
    mutationFn: (ids: string[]) => Promise.all(ids.map((id) => update(id))),
    onSuccess: (updated) => {
      const byID = new Map(updated.map((entry) => [entry.id, entry]))
      queryClient.setQueryData<T[]>(entries.queryKey, (old) =>
        old?.map((entry) => byID.get(entry.id) ?? entry),
      )
      const alert = alertOf(updated)
      if (alert) {
        // With what there was before, everything goes on.
        const [say, status] =
          alert.tone === 'red'
            ? ([toast.error, 'error'] as const)
            : ([toast.warning, 'stale'] as const)
        say(alert.label, {
          description: updated.find(({ state }) => state.status === status)?.state.error,
        })
      } else {
        toast.success(
          updated.length === 1
            ? `已更新“${updated[0]!.name}”`
            : `已更新 ${updated.length} 个${label}`,
        )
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
  return { library, list, sorting, refresh, refreshing, remove }
}

export const useSources = () =>
  useLibrary('sources', queries.sources, api.refreshSource, api.deleteSource, api.reorderSources)

export const useRuleSets = () =>
  useLibrary(
    'rulesets',
    queries.ruleSets,
    api.refreshRuleSet,
    api.deleteRuleSet,
    api.reorderRuleSets,
  )
