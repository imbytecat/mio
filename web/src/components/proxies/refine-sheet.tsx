import { useQuery } from '@tanstack/react-query'
import { LibraryBigIcon, RotateCcwIcon } from 'lucide-react'
import { useMemo, useState } from 'react'

import { ProblemNotice } from '@/components/form/fields'
import {
  alters,
  edited,
  forcedText,
  incomplete,
  namingText,
  processingOf,
  providersOf,
  RULE_FIELDS,
  SETTABLE,
  sourceNameProblem,
  type Provider,
  type RuleErrors,
} from '@/components/library/model'
import { NodeComparison } from '@/components/library/node-comparison'
import { FilterFields, ForcedSettings, NamingFields } from '@/components/library/processing'
import { useSwitches } from '@/components/library/use-switches'
import { keyOfProblem, ruleError, useFilterText } from '@/components/node-filter'
import { OutboundPicker } from '@/components/outbound-picker'
import { Button } from '@/components/ui/button'
import { confirmLeave, guarded } from '@/components/ui/confirm'
import { Cancel, SheetContent, SheetLayout } from '@/components/ui/dialog'
import { Field } from '@/components/ui/field'
import { Fold } from '@/components/ui/fold'
import { Input } from '@/components/ui/input'
import { Panes, WIDE } from '@/components/ui/panes'
import { errorMessage } from '@/lib/api'
import { isOff } from '@/lib/config'
import { downloading, isAbsence } from '@/lib/library'
import { queries } from '@/lib/query'
import { renameProvider } from '@/lib/refs'
import type { PreviewNode, Source } from '@/lib/types'
import { useLast } from '@/lib/use-last'
import { edit } from '@/lib/yaml/doc'
import { change, diagnosticsAt, shownText, useDiagnostics, useDoc, useEditor } from '@/store/editor'
import { usePreview } from '@/store/inspect'

import { refinement, setRefinement, type RefinementEdits } from './refinement'
import { nodesOf } from './use-source'

const NONE: PreviewNode[] = []

/** What the library does to the nodes, which comes before what is set here. */
function Given({ source, onEdit }: { source: Source; onEdit: () => void }) {
  const given = processingOf(source)
  const kept = useFilterText(given)
  const all = [kept, namingText(given), forcedText(given)].filter(Boolean).join(' · ')
  if (!all) return null
  return (
    <div className="flex items-start gap-2 rounded-lg bg-muted/70 px-3 py-2.5 text-xs leading-relaxed">
      <LibraryBigIcon className="mt-[3px] size-3.5 shrink-0 text-muted-foreground" />
      <p className="min-w-0 flex-1 wrap-anywhere">
        <span className="text-muted-foreground">节点库的设置：</span>
        {all}
      </p>
      <button type="button" className="shrink-0 text-brand hover:underline" onClick={onEdit}>
        修改
      </button>
    </div>
  )
}

interface Props {
  /** Opens at its name. */
  naming: boolean
  onEditSource: (source: Source) => void
  onDone: () => void
}

/** What a profile sets for a source itself, with what comes of its nodes. */
export function RefineSheet({ name, ...props }: Props & { name: string }) {
  const doc = useDoc()
  const now = useMemo(() => providersOf(doc).find((p) => p.name === name), [doc, name])
  // The sheet still shows it while it closes, whatever it is called by then.
  const provider = useLast(now)
  return provider && <Settings provider={provider} {...props} />
}

function Settings({
  provider,
  naming,
  onEditSource,
  onDone,
}: Props & {
  provider: Provider
}) {
  const { name, node } = provider
  const doc = useDoc()
  const text = useEditor(shownText)
  const profile = useEditor((s) => s.name)
  const library = useQuery(queries.sources)
  const source = library.data?.find((s) => s.id === provider.id)
  const [typed, setTyped] = useState(name)
  const called = typed.trim()
  const nameProblem = sourceNameProblem(doc, called, name)
  // Only what is changed here is written, so what others change meanwhile stays.
  const [edits, setEdits] = useState<RefinementEdits>({})
  const form = useMemo(() => edited(refinement(provider), edits), [provider, edits])
  const put = (next: RefinementEdits) => setEdits((was) => edited(was, next))
  const unsaved = () => typed !== name || alters(refinement(provider), edits)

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
  // What was wrong before and has no field here keeps nobody from saving.
  const before = diagnosticsAt(useDiagnostics(), 'proxy-providers', name).map((d) => d.message)
  const wrong =
    Boolean(error) ||
    problems.some((d) => d.level === 'error' && !(others.includes(d) && before.includes(d.message)))

  // Nothing comes of an expression that cannot be read: the nodes from before stay.
  const nodes = useLast(broken ? null : data?.preview) ?? NONE
  const kept = nodes.filter((n) => !n.dropped).length
  const { switches, byName } = useSwitches(nodes, form.excludeFilter, (excludeFilter) =>
    put({ excludeFilter }),
  )

  const blocked = !next || nameProblem !== null || incomplete(form.renames) || (settled && wrong)
  const save = () => {
    const label = called === name ? `修改“${name}”的单独设置` : `来源“${name}”重命名为“${called}”`
    const saved = change(label, (d, shared) => {
      setRefinement(d, name, edits)
      if (called !== name) renameProvider(d, shared, name, called)
    })
    if (saved) onDone()
  }
  const editSource = async (source: Source) => {
    if (!unsaved() || (await confirmLeave())) onEditSource(source)
  }
  return (
    <SheetContent className={WIDE} {...guarded(unsaved, onDone)}>
      <SheetLayout
        bodyClassName="flex flex-col overflow-hidden p-0"
        title={`单独设置“${name}”`}
        description={
          isOff(node) || source?.disabled
            ? '已停用，重新启用后生效。'
            : `只对“${profile}”生效，节点库和其他配置不变。`
        }
        footer={
          <>
            <Button
              variant="ghost"
              className="mr-auto max-sm:px-1"
              disabled={!alters(form, refinement())}
              onClick={() => setEdits(refinement())}
            >
              <RotateCcwIcon />
              清除单独设置
            </Button>
            <Cancel />
            <Button disabled={blocked} onClick={save}>
              保存
            </Button>
          </>
        }
      >
        <Panes
          labels={{
            settings: '单独设置',
            result: settled ? `预览 ${kept} / ${nodes.length}` : '正在更新…',
          }}
          result={
            <NodeComparison
              nodes={nodes}
              busy={!settled || downloading(state)}
              message={message && <p className="text-destructive">{message}</p>}
              switches={switches}
              none={
                source?.state.count === 0 && source.state.total ? '节点都已在节点库停用' : undefined
              }
            />
          }
        >
          <form
            className="grid grid-cols-1 gap-5"
            onSubmit={(e) => {
              e.preventDefault()
              if (!blocked) save()
            }}
          >
            {others.length > 0 && <ProblemNotice problems={others} />}
            <Field
              label="名称"
              error={nameProblem}
              aside={
                source &&
                source.name !== called && (
                  <button
                    type="button"
                    className="min-w-0 truncate text-xs text-brand hover:underline"
                    onClick={() => setTyped(source.name)}
                  >
                    改用节点库的名称“{source.name}”
                  </button>
                )
              }
            >
              <Input
                value={typed}
                autoFocus={naming}
                onFocus={(e) => naming && e.target.select()}
                onChange={(e) => setTyped(e.target.value)}
              />
            </Field>
            {source && <Given source={source} onEdit={() => void editSource(source)} />}
            <FilterFields
              value={form}
              onChange={put}
              types={nodes.map((n) => n.type)}
              errors={errors}
              byName={byName}
            />
            <div className="grid grid-cols-1 gap-4">
              <Fold
                title="前置代理"
                summary="经另一个节点连接这些节点"
                set={form.dialer && `经“${form.dialer}”连接`}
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
                summary="前后缀和文字替换"
                set={namingText(form)}
                forceOpen={incomplete(form.renames) || errors.renames !== undefined}
              >
                <NamingFields value={form} onChange={put} errors={errors} />
              </Fold>
              <Fold
                title="连接参数"
                summary="UDP、TCP Fast Open 等"
                set={[forcedText(form), ...form.more].filter(Boolean).join('、')}
              >
                <div className="grid gap-2">
                  <ForcedSettings
                    value={form}
                    onChange={put}
                    settings={SETTABLE}
                    given={source?.set}
                  />
                  {form.more.length > 0 && (
                    <p className="text-xs text-muted-foreground">
                      在 YAML 中设置的 {form.more.join('、')} 会保留
                    </p>
                  )}
                </div>
              </Fold>
            </div>
            <button type="submit" hidden />
          </form>
        </Panes>
      </SheetLayout>
    </SheetContent>
  )
}
