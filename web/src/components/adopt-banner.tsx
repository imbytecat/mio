import { useMutation } from '@tanstack/react-query'
import { BookMarkedIcon, LibraryBigIcon } from 'lucide-react'
import { toast } from 'sonner'

import { sourcesChanged } from '@/components/library/source-sheet'
import { ruleSetsChanged } from '@/components/rulesets/sheet'
import { Button } from '@/components/ui/button'
import { api, errorMessage } from '@/lib/api'
import type { Adoption, Diagnostic, Moved } from '@/lib/types'
import { setText, useDiagnostics, useEditor } from '@/store/editor'

const NODES = new Set(['proxies', 'proxy-providers'])

/** Whether moving into the node library, rather than the rule library, fixes it. */
const ofNodes = (d: Diagnostic) => NODES.has(String(d.path[0]))

function said(m: Moved, unit: string): string {
  const made = m.created.length
  const kept = m.reused.length
  const names = [...m.created, ...m.reused].join('、')
  if (made && kept) return `新建了 ${made} ${unit}，复用了 ${kept} ${unit}：${names}`
  if (made) return `新建了 ${made} ${unit}：${names}`
  return `复用了 ${kept} ${unit}：${names}`
}

/** What moving the config's own nodes and rules did. */
function announce(res: Adoption) {
  const nodes = res.sources.created.length + res.sources.reused.length > 0
  const rules = res.ruleSets.created.length + res.ruleSets.reused.length > 0
  const lines = [
    nodes && `节点库：${said(res.sources, '项')}`,
    rules && `规则库：${said(res.ruleSets, '个规则集合')}`,
  ].filter(Boolean)
  toast.success(nodes && rules ? '已移入节点库和规则库' : nodes ? '已移入节点库' : '已移入规则库', {
    description: lines.join('；'),
  })
}

/**
 * Offers to move what the config writes itself into the libraries: nodes
 * and proxy-providers into the node library, rules into the rule library.
 * The server moves both at once.
 */
export function AdoptBanner({ scope }: { scope: 'nodes' | 'rules' }) {
  const diagnostics = useDiagnostics()
  const fixes = diagnostics.filter((d) => d.fix === 'adopt' && ofNodes(d) === (scope === 'nodes'))
  const adopt = useMutation({
    mutationFn: () => {
      const { text, name } = useEditor.getState()
      return api.adopt(text, name)
    },
    onSuccess: (res) => {
      setText(res.text, '移入节点库和规则库')
      sourcesChanged()
      ruleSetsChanged()
      announce(res)
    },
    onError: (err) => toast.error(errorMessage(err)),
  })
  if (fixes.length === 0) return null

  let message: string
  if (scope === 'nodes') {
    const loose = fixes.some((d) => d.path[0] === 'proxies')
    const providers = fixes.filter((d) => d.path[0] === 'proxy-providers').length
    const what = [loose && '节点', providers > 0 && `${providers} 个代理集合`]
      .filter(Boolean)
      .join('和')
    const how = [
      providers > 0 && '代理集合变成节点库里的订阅或一组节点',
      loose && '直接写的节点放进一组',
    ]
      .filter(Boolean)
      .join('，')
    message = `配置里直接写着${what}，移入节点库后才能使用。${how}，节点库里已有相同内容的直接复用。`
  } else {
    message = `有 ${fixes.length} 处规则直接写在配置里，移入规则库后才能使用。Mio 会把它们整理成规则集合，规则库里已有相同内容的直接复用。`
  }
  const Icon = scope === 'nodes' ? LibraryBigIcon : BookMarkedIcon
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-lg border border-brand/25 bg-brand/5 px-3 py-2 text-sm">
      <Icon className="size-4 shrink-0 text-brand" />
      <span className="min-w-0 flex-1">{message}</span>
      <Button size="xs" onClick={() => adopt.mutate()} disabled={adopt.isPending}>
        {scope === 'nodes' ? '移入节点库' : '移入规则库'}
      </Button>
    </div>
  )
}
