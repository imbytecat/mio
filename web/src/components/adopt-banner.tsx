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
  if (made && kept) return `新建 ${made} ${unit}，复用 ${kept} ${unit}：${names}`
  if (made) return `新建 ${made} ${unit}：${names}`
  return `复用 ${kept} ${unit}：${names}`
}

/** What moving the config's own nodes and rules did. */
function announce(res: Adoption) {
  const nodes = res.sources.created.length + res.sources.reused.length > 0
  const rules = res.ruleSets.created.length + res.ruleSets.reused.length > 0
  const lines = [
    nodes && `节点库：${said(res.sources, '项')}`,
    rules && `规则库：${said(res.ruleSets, '个规则集')}`,
  ].filter(Boolean)
  toast.success(nodes && rules ? '已导入节点库和规则库' : nodes ? '已导入节点库' : '已导入规则库', {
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
      setText(res.text, '导入节点库和规则库')
      sourcesChanged()
      ruleSetsChanged()
      announce(res)
    },
    onError: (err) => toast.error(errorMessage(err)),
  })
  if (fixes.length === 0) return null

  const message =
    scope === 'nodes'
      ? '配置包含尚未导入节点库的节点来源。相同来源将自动复用。'
      : '部分规则需导入规则库后才能使用。相同规则集将自动复用。'
  const Icon = scope === 'nodes' ? LibraryBigIcon : BookMarkedIcon
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-lg border border-brand/25 bg-brand/5 px-3 py-2 text-sm">
      <Icon className="size-4 shrink-0 text-brand" />
      <span className="min-w-0 flex-1">{message}</span>
      <Button size="xs" onClick={() => adopt.mutate()} disabled={adopt.isPending}>
        {scope === 'nodes' ? '导入节点库' : '导入规则库'}
      </Button>
    </div>
  )
}
