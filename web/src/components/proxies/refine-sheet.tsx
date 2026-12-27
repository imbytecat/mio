import { RotateCcwIcon } from 'lucide-react'
import { useMemo, useState } from 'react'
import { toast } from 'sonner'

import { ProblemNotice } from '@/components/form/fields'
import {
  alters,
  edited,
  forcedText,
  incomplete,
  namingText,
  RULE_FIELDS,
  SETTABLE,
  type Provider,
  type RuleErrors,
} from '@/components/library/model'
import { NodeComparison } from '@/components/library/node-comparison'
import { FilterFields, ForcedSettings, NamingFields } from '@/components/library/processing'
import { keyOfProblem, ruleError } from '@/components/node-filter'
import { OutboundPicker } from '@/components/outbound-picker'
import { Button } from '@/components/ui/button'
import { guarded } from '@/components/ui/confirm'
import { Cancel, SheetContent, SheetLayout } from '@/components/ui/dialog'
import { Fold } from '@/components/ui/fold'
import { Panes, WIDE } from '@/components/ui/panes'
import { errorMessage } from '@/lib/api'
import { downloading, isAbsence } from '@/lib/library'
import { exactly, partsOf, toggle } from '@/lib/patterns'
import type { PreviewNode } from '@/lib/types'
import { useLast } from '@/lib/use-last'
import { edit } from '@/lib/yaml/doc'
import { change, diagnosticsAt, shownText, useEditor } from '@/store/editor'
import { usePreview } from '@/store/inspect'

import { refinement, setRefinement, type RefinementEdits } from './refinement'
import { nodesOf } from './use-source'

const NONE: PreviewNode[] = []

/** What a profile does with the nodes of a source, with what comes out of it. */
export function RefineSheet({ provider, onDone }: { provider: Provider; onDone: () => void }) {
  const name = provider.name
  const text = useEditor(shownText)
  const profile = useEditor((s) => s.name)
  // Only what is changed here is written, so what others change meanwhile stays.
  const [edits, setEdits] = useState<RefinementEdits>({})
  const form = useMemo(() => edited(refinement(provider), edits), [provider, edits])
  const put = (next: RefinementEdits) => setEdits((was) => edited(was, next))

  const next = useMemo(() => edit(text, (d) => setRefinement(d, name, edits)), [text, name, edits])
  const preview = usePreview(next, name)
  const { data, settled } = preview
  const state = data?.providers[name]
  // Why there are no nodes is told beside where they would be, and is no
  // fault of what is set here.
  const problems = diagnosticsAt(data?.diagnostics ?? [], 'proxy-providers', name).filter(
    (d) => !isAbsence(d),
  )
  const errors: RuleErrors = Object.fromEntries(
    Object.entries(RULE_FIELDS).map(([key, field]) => [field, ruleError(problems, key)]),
  )
  const broken = Object.values(errors).find((error) => error !== undefined)
  // The rest has no field of its own.
  const others = problems.filter((d) => !(keyOfProblem(d) in RULE_FIELDS))
  const error = preview.error ? errorMessage(preview.error) : data?.error?.message
  const message = error ?? broken ?? state?.error
  const wrong = Boolean(error) || problems.some((p) => p.level === 'error')

  // Nothing comes of an expression that cannot be read: the nodes from before stay.
  const nodes = useLast(broken ? null : data?.preview) ?? NONE
  const kept = nodes.filter((n) => !n.dropped).length

  // Nodes left out one by one show in the list, not among the keywords.
  const single = useMemo(() => new Set(nodes.map((n) => exactly(n.original ?? n.name))), [nodes])
  const dropped = partsOf(form.excludeFilter)
  const byHand = dropped.filter((p) => single.has(p)).length

  const save = () => {
    if (!change(`调整「${name}」的节点`, (d) => setRefinement(d, name, edits))) return
    toast.success('已保存到草稿')
    onDone()
  }
  return (
    <SheetContent className={WIDE} {...guarded(() => alters(refinement(provider), edits), onDone)}>
      <SheetLayout
        bodyClassName="flex flex-col overflow-hidden p-0"
        title={`筛选和设置「${name}」`}
        description={`只影响「${profile}」。对所有配置生效的设置在节点库中修改。`}
        footer={
          <>
            <Button
              variant="ghost"
              className="mr-auto max-sm:px-1"
              onClick={() => setEdits(refinement())}
            >
              <RotateCcwIcon />
              恢复默认
            </Button>
            <Cancel />
            <Button
              disabled={!next || incomplete(form.renames) || (settled && wrong)}
              onClick={save}
            >
              保存
            </Button>
          </>
        }
      >
        <Panes
          labels={{
            settings: '筛选和设置',
            result: settled ? `预览 ${kept} / ${nodes.length}` : '正在更新…',
          }}
          result={
            <NodeComparison
              nodes={nodes}
              busy={!settled || downloading(state)}
              message={message && <p className="text-destructive">{message}</p>}
              selection={{
                excluded: (n) => dropped.includes(exactly(n)),
                toggle: (n) => put({ excludeFilter: toggle(form.excludeFilter, exactly(n)) }),
              }}
            />
          }
        >
          <div className="grid grid-cols-1 gap-5">
            {others.length > 0 && <ProblemNotice problems={others} />}
            <FilterFields
              value={form}
              onChange={put}
              types={nodes.map((n) => n.type)}
              errors={errors}
              elsewhere={single}
              aside={
                byHand > 0 && (
                  <button
                    type="button"
                    className="text-xs text-brand"
                    onClick={() =>
                      put({ excludeFilter: dropped.filter((p) => !single.has(p)).join('`') })
                    }
                  >
                    清除逐个排除的节点（{byHand}）
                  </button>
                )
              }
            />
            <div className="grid grid-cols-1 gap-4">
              <Fold
                title="前置代理"
                summary={
                  form.dialer ? `经「${form.dialer}」连接` : '先连接另一个节点，再连接这些节点'
                }
              >
                <OutboundPicker
                  aria-label="前置代理"
                  value={form.dialer}
                  onChange={(dialer) => put({ dialer })}
                  include={['groups', 'proxies']}
                  exclude={nodesOf(name)}
                  clearable
                  placeholder="不使用"
                />
              </Fold>
              <Fold
                title="修改名称"
                summary={namingText(form) || '前后缀和文字替换'}
                forceOpen={incomplete(form.renames) || errors.renames !== undefined}
              >
                <NamingFields value={form} onChange={put} errors={errors} />
              </Fold>
              <Fold
                title="连接参数"
                summary={
                  [forcedText(form), ...form.more].filter(Boolean).join('、') ||
                  'UDP、TCP Fast Open 等'
                }
              >
                <div className="grid gap-2">
                  <ForcedSettings value={form} onChange={put} settings={SETTABLE} />
                  {form.more.length > 0 && (
                    <p className="text-xs text-muted-foreground">
                      在 YAML 中设置的 {form.more.join('、')} 也会生效，保存时保留。
                    </p>
                  )}
                </div>
              </Fold>
            </div>
          </div>
        </Panes>
      </SheetLayout>
    </SheetContent>
  )
}
