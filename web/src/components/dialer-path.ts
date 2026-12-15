import type { NodeInspection } from '../api.ts'

type NodeInfo = NodeInspection['nodes'][number]
type Group = NodeInspection['groups'][number]
export type Hop = { name: string; kind: 'entry' | 'automatic' | 'exit'; mode?: string }
export type Path = {
  hops: Hop[]
  choices: { group: Group; member: string }[]
  issue?: string
  direct: boolean
}

// The name in dialer-proxy points towards the client. Resolve it backwards,
// then show only the resulting network hops, never all members of a group.
export function connectionPath(
  exit: NodeInfo,
  nodes: ReadonlyMap<string, NodeInfo>,
  groups: ReadonlyMap<string, Group>,
  selected: ReadonlyMap<string, string>,
): Path {
  const hops: Hop[] = [{ name: exit.name, kind: 'exit' }]
  const result: Path = { hops, choices: [], direct: false }
  const visited = new Set([exit.name])
  let ref = exit.via
  while (ref) {
    if (visited.has(ref)) return { ...result, issue: `前置代理循环引用了「${ref}」` }
    visited.add(ref)
    if (ref === 'DIRECT') {
      result.direct = true
      break
    }
    if (ref === 'REJECT' || ref === 'REJECT-DROP')
      return { ...result, issue: `${ref} 会阻止连接到落地节点` }
    const group = groups.get(ref)
    if (group) {
      const choice = selected.get(ref)
      const member =
        choice && group.proxies.includes(choice) ? choice : group.automatic ? '' : group.proxies[0]
      if (member === undefined || !group.proxies.length)
        return { ...result, issue: `前置代理组「${ref}」中没有可用成员` }
      result.choices.push({ group, member })
      if (!member) {
        hops.push({ name: ref, kind: 'automatic', mode: group.mode })
        break
      }
      ref = member
      continue
    }
    const node = nodes.get(ref)
    if (!node) return { ...result, issue: `此列表未包含前置代理「${ref}」，请在完整配置中查看` }
    hops.push({ name: node.name, kind: 'entry' })
    ref = node.via
  }
  hops.reverse()
  return result
}
