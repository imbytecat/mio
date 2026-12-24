import { CodeIcon } from 'lucide-react'
import { useLocation, useParams } from 'wouter'
import { Scalar } from 'yaml'

import { Differences } from '@/components/distribution/differences'
import { DraftPreviewButton } from '@/components/distribution/output-preview'
import { useTargets } from '@/components/distribution/targets'
import { showInYaml, useLocked } from '@/components/form/model'
import { OwnSettings } from '@/components/form/own-settings'
import { FormPage, PageProblems } from '@/components/form/page'
import { goTo } from '@/components/problems'
import { Button } from '@/components/ui/button'
import { Segmented } from '@/components/ui/menu'
import { Empty, Loading } from '@/components/ui/misc'
import { errorMessage } from '@/lib/api'
import type { Target } from '@/lib/types'
import { keyOf, root, section, setTop } from '@/lib/yaml'
import { change, docOf, useEditor } from '@/store/editor'

/** Opens the YAML page at the section of a format, which gets one when it has none. */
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

export function TargetsPage() {
  const { format } = useParams<{ format?: string }>()
  const [, go] = useLocation()
  const targets = useTargets()
  const target = targets.data?.find((t) => t.id === format) ?? targets.data?.[0]
  if (!target) {
    return targets.error ? (
      <Empty
        title="无法加载输出格式"
        action={<Button onClick={() => void targets.refetch()}>重试</Button>}
      >
        {errorMessage(targets.error)}
      </Empty>
    ) : (
      <Loading />
    )
  }
  return (
    <FormPage>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <Segmented
          value={target.id}
          onChange={(id) => go(`/targets/${id}`, { replace: true })}
          options={targets.data!.map((t) => ({ value: t.id, label: t.name }))}
        />
        {target.requires && (
          <span className="text-xs text-muted-foreground max-sm:order-last max-sm:basis-full">
            需要 {target.requires}
          </span>
        )}
        <div className="ml-auto">
          <DraftPreviewButton format={target.id} />
        </div>
      </div>
      <TargetView key={target.id} target={target} />
    </FormPage>
  )
}
