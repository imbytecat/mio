// How a profile takes sources of the node library in, and lets go of them.
import { toast } from 'sonner'
import { isMap } from 'yaml'

import { readGroups, type GroupView } from '@/components/groups/model'
import { addSource, assignSource, dropSource, type Provider } from '@/components/library/model'
import { switchIn } from '@/components/switched'
import { confirm } from '@/components/ui/confirm'
import { findKeyed, seqOf, setOff } from '@/lib/config'
import { exactly, partsOf, toggle } from '@/lib/patterns'
import { outboundsInUse } from '@/lib/refs'
import type { Node, Source } from '@/lib/types'
import { quotedFew } from '@/lib/utils'
import { docOf } from '@/lib/yaml/doc'
import { setValue, str } from '@/lib/yaml/values'
import { change, undoable, useEditor } from '@/store/editor'

/** The names devices get the nodes of a source under, once they are known; it goes by its key. */
export const nodesOf = (provider: string): string[] =>
  (useEditor.getState().inspection?.nodes ?? [])
    .filter((n) => n.provider === provider)
    .map((n) => n.name)

const namesOf = (things: { name: string }[]) => things.map((t) => t.name)

/** What there is to say of the groups a source joined, or did not. */
function joinedText(joined: string[], groups: GroupView[]): string {
  if (joined.length > 0) return `已加入策略组${quotedFew(joined, '个')}`
  return groups.some((g) => g.all) ? '' : '暂无策略组使用，请在“策略组”中添加'
}

/** Has the profile use sources; tells what there is to say of that, or undefined when it could not. */
export function takeSources(sources: Source[]): string | undefined {
  let said = ''
  const taken = change(`使用${quotedFew(namesOf(sources), '个来源')}`, (d) => {
    const joined = new Set(sources.flatMap((src) => addSource(d, src)))
    said = joinedText([...joined], readGroups(d))
  })
  return taken ? said : undefined
}

/** Puts a source in the place of one that is missing. */
export function assign({ key, name }: Provider, src: Source) {
  const label = `将“${name}”更换为“${src.name}”`
  if (change(label, (d, shared) => assignSource(d, shared, key, src)))
    toast.success(`“${name}”已更换为“${src.name}”`)
}

/** Switches a source off in the profile, or on again, which its entry in the library may still be. */
export const switchUse = ({ key, name }: Provider, off: boolean, source?: Source) =>
  switchIn(
    `“${name}”`,
    off,
    nodesOf(key),
    (d) => {
      const node = findKeyed(d, 'proxy-providers', key)?.node
      if (node) setOff(node, off)
    },
    off ? '不影响节点库和其他配置' : source?.disabled ? '来源在节点库中仍处于停用状态' : '',
  )

/** What a profile leaves a node of a source out by. */
export const patternOf = (node: Node): string => exactly(node.given ?? node.name)

/** Switches a node off in the profile, or on again: `at` its place in the config, or in its source. */
export const switchNode = (node: Node, at: number | null, off: boolean) =>
  switchIn(`节点“${node.name}”`, off, [node.name], (d) => {
    if (at !== null) {
      const own = seqOf(d, 'proxies')?.items[at]
      if (isMap(own)) setOff(own, off)
      return
    }
    const provider = findKeyed(d, 'proxy-providers', node.provider)?.node
    const filter = str(provider?.get('exclude-filter'))
    if (provider && partsOf(filter).includes(patternOf(node)) !== off)
      setValue(d, provider, 'exclude-filter', toggle(filter, patternOf(node)))
  })

/** Stops the profile using a source; asks first when that leaves something without nodes. */
export async function drop({ key, name }: Provider) {
  const doc = docOf(useEditor.getState().text)
  const users = readGroups(doc).filter((g) => g.use.includes(key))
  const emptied = users.filter((g) => !g.all && g.proxies.length === 0 && g.use.length === 1)
  // Its nodes that groups, rules and dialers name, which then point nowhere.
  const inUse = outboundsInUse(doc)
  const named = nodesOf(key).filter((n) => inUse.has(n))
  if (emptied.length > 0 || named.length > 0) {
    const ok = await confirm({
      title: `从配置中移除“${name}”？`,
      description: (
        <>
          {users.length > 0 && `将同时从策略组${quotedFew(namesOf(users), '个')}中移除。`}
          {emptied.length > 0 && (
            <span className="mt-2 block text-warning">
              {quotedFew(namesOf(emptied), '个策略组')}将没有任何节点。
            </span>
          )}
          {named.length > 0 && (
            <span className="mt-2 block text-warning">
              {quotedFew(named, '个节点')}仍被策略组、规则或前置代理引用，发布前请修改。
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
  const edited = change(`移除“${name}”`, (d, shared) => {
    found = dropSource(d, shared, key)
  })
  if (edited && found)
    toast.success(`已从配置中移除“${name}”`, {
      description: '不影响节点库和其他配置。',
      ...undoable(),
    })
}
