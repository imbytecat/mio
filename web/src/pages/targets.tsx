import { CodeIcon } from 'lucide-react'
import { useLocation, useParams } from 'wouter'
import { Scalar } from 'yaml'

import { showInYaml } from '@/components/form/model'
import { OwnSettings } from '@/components/form/own-settings'
import { FormPage, PageProblems } from '@/components/form/page'
import { goTo, levelOf } from '@/components/problems'
import { Differences } from '@/components/targets/differences'
import { DraftPreviewButton } from '@/components/targets/output-preview'
import { useTargets } from '@/components/targets/targets'
import { Awaiting } from '@/components/ui/awaiting'
import { Button } from '@/components/ui/button'
import { Segmented } from '@/components/ui/menu'
import { section, setTop } from '@/lib/config'
import type { Diagnostic, Target } from '@/lib/types'
import { cn } from '@/lib/utils'
import { docOf, root } from '@/lib/yaml/doc'
import { keyOf } from '@/lib/yaml/values'
import { change, diagnosticsAt, useDiagnostics, useEditor, useLocked } from '@/store/editor'

/** Opens the YAML page at the section of a client, which gets one when it has none. */
function editSection({ id, name }: Target) {
  const draft = () => docOf(useEditor.getState().text)
  const add = () =>
    // Written as "dae:", ready to go on typing.
    change(`添加 ${name} 设置`, (doc) =>
      setTop(doc, id, Object.assign(new Scalar(null), { source: '' })),
    )
  if (section(draft(), id) || add())
    showInYaml(root(draft()).items.find((p) => keyOf(p.key) === id)?.key)
}

function TargetView({ target }: { target: Target }) {
  const { id, name, settings } = target
  const locked = useLocked()
  return (
    <>
      <Differences target={target} onPick={goTo} />
      <div className="flex items-center gap-3 px-1 pt-3">
        <div className="min-w-0 flex-1">
          <h2 className="text-sm font-semibold tracking-tight">{name} 设置</h2>
          <p className="mt-0.5 text-xs leading-relaxed text-muted-foreground">
            只对 {name} 生效。这里没有的设置可以写在 YAML 的 {id} 部分，写法与 {name} 的文档相同。
          </p>
        </div>
        <Button variant="outline" size="sm" disabled={locked} onClick={() => editSection(target)}>
          <CodeIcon />
          编辑 YAML
        </Button>
      </div>
      <PageProblems address={`targets/${id}`} />
      {settings.map((group) => (
        <OwnSettings
          key={group.title}
          id={`targets.${id}.${group.title}`}
          title={group.title}
          base={[id]}
          settings={group.settings}
        />
      ))}
    </>
  )
}

/** Says of a client that is not shown that its settings have problems. */
function Marked({ problems }: { problems: Diagnostic[] }) {
  if (problems.length === 0) return null
  const failing = levelOf(problems) === 'error'
  return (
    <span
      role="img"
      aria-label={failing ? '有错误' : '有警告'}
      className={cn('size-1.5 rounded-full', failing ? 'bg-destructive' : 'bg-warning')}
    />
  )
}

export function TargetsPage() {
  const { target: id } = useParams<{ target?: string }>()
  const problems = useDiagnostics()
  const [, go] = useLocation()
  const targets = useTargets()
  const target = targets.data?.find((t) => t.id === id) ?? targets.data?.[0]
  if (!target) return <Awaiting of={targets} className="h-full" />
  return (
    <FormPage>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <Segmented
          aria-label="客户端"
          value={target.id}
          onChange={(id) => go(`/targets/${id}`, { replace: true })}
          options={targets.data!.map((t) => ({
            value: t.id,
            label: t.name,
            mark: <Marked problems={diagnosticsAt(problems, t.id)} />,
          }))}
        />
        {target.requires && (
          <span className="text-xs text-muted-foreground max-sm:order-last max-sm:basis-full">
            需要 {target.requires}
          </span>
        )}
        <div className="ml-auto">
          <DraftPreviewButton target={target.id} />
        </div>
      </div>
      <TargetView key={target.id} target={target} />
    </FormPage>
  )
}
