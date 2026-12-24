import { useMutation } from '@tanstack/react-query'
import { ArrowRightLeftIcon, BookMarkedIcon, LibraryBigIcon } from 'lucide-react'
import { toast } from 'sonner'

import { phrase } from '@/components/form/fields'
import { libraryChanged } from '@/components/library/use-library'
import { Button } from '@/components/ui/button'
import { api, errorMessage } from '@/lib/api'
import type { Adoption, Diagnostic, Moved } from '@/lib/types'
import { setTextFrom, useDiagnostics, useEditor } from '@/store/editor'

type Scope = 'nodes' | 'rules' | 'settings'

/** Where what a diagnostic is about moves to: a library, or the settings of Mihomo. */
function scopeOf({ path: [key] }: Diagnostic): Scope {
  if (key === 'proxies' || key === 'proxy-providers') return 'nodes'
  return key === 'rules' || key === 'rule-providers' ? 'rules' : 'settings'
}

/** What of it is in the library now; empty when nothing had to move. */
function said(m: Moved, unit: string): string {
  const made = m.created.length
  const kept = m.reused.length
  const names = [...m.created, ...m.reused].join('、')
  if (made && kept) return `新建 ${made} ${unit}，复用 ${kept} ${unit}：${names}`
  if (made) return `新建 ${made} ${unit}：${names}`
  return kept ? `复用 ${kept} ${unit}：${names}` : ''
}

/** The setting a diagnostic is about, without the group it is in. */
const settingOf = ({ path }: Diagnostic) =>
  path.filter((key) => typeof key === 'string' && key !== 'proxy-groups').join('.')

/** What was moved, in a few words and in detail. */
function summary({ sources, ruleSets, settings }: Adoption) {
  const parts = [
    { action: '导入', name: '节点库', items: said(sources, '项') },
    { action: '导入', name: '规则库', items: said(ruleSets, '个规则集') },
    { action: '移动', name: 'Mihomo 设置', items: settings.join('、') },
  ].filter((p) => p.items)
  return {
    title: parts.map(({ action, name }) => phrase(action, name)).join('，'),
    // One part is named by the title.
    details: parts
      .map(({ name, items }) => (parts.length > 1 ? `${name}：${items}` : items))
      .join('；'),
  }
}

const TEXT = {
  nodes: {
    icon: LibraryBigIcon,
    message: () => '配置包含尚未导入节点库的节点来源。相同来源将自动复用。',
    action: '导入节点库',
  },
  rules: {
    icon: BookMarkedIcon,
    message: () => '部分规则需导入规则库后才能使用。相同规则集将自动复用。',
    action: '导入规则库',
  },
  settings: {
    icon: ArrowRightLeftIcon,
    message: (keys: string[]) =>
      `${keys.slice(0, 3).join('、')}${keys.length > 3 ? ` 等 ${keys.length} 项` : ' '}只属于 Mihomo，移到「输出格式」的 Mihomo 设置后继续有效。`,
    action: '移动',
  },
}

/**
 * Offers to move what does not belong into the common part of a config:
 * nodes and proxy-providers into the node library, rules into the rule
 * library, and settings only Mihomo has into its section. The server moves
 * all of it at once.
 */
export function AdoptBanner({ scope }: { scope: Scope }) {
  const diagnostics = useDiagnostics()
  const fixes = diagnostics.filter((d) => d.fix === 'adopt' && scopeOf(d) === scope)
  const adopt = useMutation({
    mutationFn: async () => {
      const from = useEditor.getState()
      return { from, res: await api.adopt(from.text, from.name) }
    },
    onSuccess: ({ from, res }) => {
      libraryChanged('sources', 'rulesets')
      const { title, details } = summary(res)
      if (!title) toast.warning('没有可以移动的内容，请先处理其他问题')
      else if (setTextFrom(from, res.text, title))
        toast.success(`已${title}`, { description: details })
      else
        toast.warning('导入期间配置有修改，未更新草稿', {
          description: '请重新导入，已入库的内容将自动复用。',
        })
    },
    onError: (err) => toast.error(errorMessage(err)),
  })
  if (fixes.length === 0) return null

  const { icon: Icon, message, action } = TEXT[scope]
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-lg border border-brand/25 bg-brand/5 px-3 py-2 text-sm">
      <Icon className="size-4 shrink-0 text-brand" />
      <span className="min-w-0 flex-1">{message([...new Set(fixes.map(settingOf))])}</span>
      <Button size="xs" onClick={() => adopt.mutate()} disabled={adopt.isPending}>
        {action}
      </Button>
    </div>
  )
}
