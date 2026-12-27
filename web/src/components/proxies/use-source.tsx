// How a profile takes sources of the node library in, and lets go of them.
import { toast } from 'sonner'

import { readGroups, type GroupView } from '@/components/groups/model'
import { addSource, assignSource, dropSource } from '@/components/library/model'
import { confirm } from '@/components/ui/confirm'
import { outboundsInUse } from '@/lib/refs'
import type { Source } from '@/lib/types'
import { quotedFew } from '@/lib/utils'
import { docOf } from '@/lib/yaml/doc'
import { change, undoable, useEditor } from '@/store/editor'

/** The names devices get the nodes of a source under, once they are known. */
export const nodesOf = (provider: string): string[] =>
  (useEditor.getState().inspection?.nodes ?? [])
    .filter((n) => n.provider === provider)
    .map((n) => n.name)

const namesOf = (things: { name: string }[]) => things.map((t) => t.name)

/** What a source a profile starts using joined, said after the fact. */
function joinedText(joined: string[], groups: GroupView[]): string {
  if (joined.length > 0) return `已加入策略组${quotedFew(joined, '个')}`
  const all = groups.filter((g) => g.all)
  if (all.length > 0) return `已自动加入 ${all.length} 个策略组`
  return '还没有策略组使用它，可在「策略组」中添加'
}

/** Has the profile use sources; says what that did, or nothing when it could not. */
export function takeSources(sources: Source[]): string | undefined {
  let said = ''
  const taken = change(`使用${quotedFew(namesOf(sources), '个来源')}`, (d) => {
    const joined = new Set(sources.flatMap((src) => addSource(d, src).joined))
    said = joinedText([...joined], readGroups(d))
  })
  return taken ? said : undefined
}

/** Puts a source in the place of one that is missing. */
export function assign(name: string, src: Source) {
  if (change(`将「${name}」换成「${src.name}」`, (d) => assignSource(d, name, src.id)))
    toast.success(`「${name}」现在使用「${src.name}」`)
}

/** Stops the profile using a source; asks first when that leaves something without nodes. */
export async function drop(name: string) {
  const doc = docOf(useEditor.getState().text)
  const users = readGroups(doc).filter((g) => g.use.includes(name))
  const emptied = users.filter((g) => !g.all && g.proxies.length === 0 && g.use.length === 1)
  // Its nodes that groups, rules and dialers name, which then point nowhere.
  const inUse = outboundsInUse(doc)
  const named = nodesOf(name).filter((n) => inUse.has(n))
  if (emptied.length > 0 || named.length > 0) {
    const ok = await confirm({
      title: `从当前配置移除「${name}」？`,
      description: (
        <>
          {users.length > 0 && `策略组${quotedFew(namesOf(users), '个')}会同时移除它。`}
          {emptied.length > 0 && (
            <span className="mt-2 block text-warning">
              {quotedFew(namesOf(emptied), '个策略组')}将不再包含任何节点。
            </span>
          )}
          {named.length > 0 && (
            <span className="mt-2 block text-warning">
              {quotedFew(named, '个节点')}仍被策略组、规则或前置代理引用，发布前需要修改。
            </span>
          )}
        </>
      ),
      confirm: '移除',
      destructive: true,
    })
    if (!ok) return
  }
  let found = false
  const edited = change(`移除「${name}」`, (d, shared) => {
    found = dropSource(d, shared, name)
  })
  if (edited && found)
    toast.success(`已从当前配置移除「${name}」`, {
      description: '节点库和其他配置不受影响。',
      ...undoable(),
    })
}
