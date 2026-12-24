import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { RotateCcwIcon } from 'lucide-react'
import { useMemo, useState } from 'react'
import { toast } from 'sonner'

import { ProblemNotice } from '@/components/form/fields'
import { incomplete, type Provider } from '@/components/library/model'
import { typeLabel } from '@/components/library/node'
import { NodeComparison } from '@/components/library/node-comparison'
import { ForcedSettings, RenameRules } from '@/components/library/node-settings'
import { RegionChips, patternParts, togglePattern } from '@/components/region-chips'
import { Button } from '@/components/ui/button'
import { SheetContent, SheetLayout } from '@/components/ui/dialog'
import { Field, Input } from '@/components/ui/input'
import { Segmented } from '@/components/ui/menu'
import { api, errorMessage } from '@/lib/api'
import { useDebounced } from '@/lib/use-debounced'
import { cn } from '@/lib/utils'
import { edit } from '@/lib/yaml'
import { change, useEditor } from '@/store/editor'

import {
  exactPattern,
  refined,
  refinement,
  setRefinement,
  type RefinementEdits,
} from './refinement'

export function RefineSheet({ provider, onDone }: { provider: Provider; onDone: () => void }) {
  const name = provider.name
  const text = useEditor((s) => s.text)
  const profile = useEditor((s) => s.name)
  const [edits, setEdits] = useState<RefinementEdits>({})
  const form = useMemo(() => refined(refinement(provider), edits), [provider, edits])
  const patch = (v: RefinementEdits) =>
    setEdits((e) => ({ ...e, ...v, set: { ...e.set, ...v.set } }))
  const next = useMemo(() => edit(text, (d) => setRefinement(d, name, edits)), [text, name, edits])
  const draft = useDebounced(next, 220)
  const preview = useQuery({
    queryKey: ['refine', name, draft],
    placeholderData: keepPreviousData,
    queryFn: ({ signal }) => api.inspect(draft!, name, signal),
    enabled: !!draft,
    gcTime: 0,
    retry: false,
    refetchInterval: (q) => (q.state.data?.providers[name]?.status === 'pending' ? 1800 : false),
  })
  const [panel, setPanel] = useState<'settings' | 'preview'>('settings')
  const excluded = new Set(patternParts(form.exclude))
  const nodes = useMemo(() => preview.data?.preview ?? [], [preview.data])
  const disabledTypes = form.types.toLowerCase().split('|').filter(Boolean)
  const protocols = [
    ...new Set([...nodes.map((n) => n.type.toLowerCase()), ...disabledTypes]),
  ].sort()
  const manualPatterns = useMemo(
    () => new Set(nodes.map((n) => exactPattern(n.original ?? n.name))),
    [nodes],
  )
  const manualCount = Array.from(excluded).filter((p) => manualPatterns.has(p)).length
  const state = preview.data?.providers[name]
  const busy = next !== draft || preview.isFetching || state?.status === 'pending'
  const problems =
    preview.data?.diagnostics.filter(
      (d) => d.path[0] === 'proxy-providers' && d.path[1] === name,
    ) ?? []
  const error = preview.error ? errorMessage(preview.error) : preview.data?.error?.message
  const save = () => {
    if (!change('调整 ' + name + ' 的节点', (d) => setRefinement(d, name, edits))) return
    toast.success('已写入「' + profile + '」草稿')
    onDone()
  }
  return (
    <SheetContent className="md:max-w-[min(72rem,calc(100vw-1rem))]">
      <SheetLayout
        bodyClassName="flex min-h-0 flex-col gap-3 overflow-hidden p-0"
        title={'节点设置 · ' + name}
        description={'当前配置 · ' + profile}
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
            <Button variant="outline" onClick={onDone}>
              取消
            </Button>
            <Button
              disabled={
                busy ||
                !next ||
                !!error ||
                incomplete(form.rename) ||
                problems.some((p) => p.level === 'error')
              }
              onClick={save}
            >
              写入草稿
            </Button>
          </>
        }
      >
        <div className="mx-4 mt-3 grid gap-2 md:hidden">
          <Segmented
            className="[&>button]:h-9 [&>button]:flex-1"
            value={panel}
            onChange={setPanel}
            options={[
              { value: 'settings', label: '筛选与设置' },
              {
                value: 'preview',
                label: busy ? '更新中…' : '预览 ' + (state?.count ?? 0) + ' / ' + nodes.length,
              },
            ]}
          />
        </div>
        <div className="grid min-h-0 flex-1 grid-cols-1 grid-rows-[minmax(0,1fr)] md:grid-cols-[minmax(0,0.92fr)_minmax(0,1.08fr)]">
          <div
            className={cn(
              'min-w-0 overflow-y-auto overscroll-contain px-5 pb-5 max-md:col-start-1 max-md:row-start-1 md:pt-5',
              panel !== 'settings' && 'max-md:invisible',
            )}
          >
            <div className="grid min-w-0 grid-cols-1 gap-5">
              {error && <p className="text-sm text-destructive">{error}</p>}
              {state?.error && !problems.length && (
                <p className="text-sm text-warning">{state.error}</p>
              )}
              {problems.length > 0 && <ProblemNotice problems={problems} />}
              <Field label="保留节点" htmlFor="keep-pattern">
                <Input
                  id="keep-pattern"
                  type="search"
                  value={form.filter}
                  placeholder="正则表达式，留空保留全部"
                  onChange={(e) => patch({ filter: e.target.value })}
                />
                <RegionChips value={form.filter} onChange={(filter) => patch({ filter })} />
              </Field>
              <Field
                label="排除节点"
                htmlFor="drop-pattern"
                aside={
                  manualCount > 0 ? (
                    <button
                      type="button"
                      className="text-xs text-brand"
                      onClick={() =>
                        patch({
                          exclude: patternParts(form.exclude)
                            .filter((p) => !manualPatterns.has(p))
                            .join('`'),
                        })
                      }
                    >
                      清除手动排除（{manualCount}）
                    </button>
                  ) : null
                }
              >
                <Input
                  id="drop-pattern"
                  type="search"
                  value={form.exclude}
                  placeholder="正则表达式，例如 试用|过期"
                  onChange={(e) => patch({ exclude: e.target.value })}
                />
                <RegionChips
                  exclude
                  value={form.exclude}
                  onChange={(exclude) => patch({ exclude })}
                />
              </Field>
              <Field label="排除协议" htmlFor="drop-types">
                <div className="flex flex-wrap gap-1.5">
                  {protocols.map((t) => {
                    const on = disabledTypes.includes(t)
                    return (
                      <button
                        key={t}
                        type="button"
                        aria-pressed={on}
                        onClick={() =>
                          patch({
                            types: (on
                              ? disabledTypes.filter((k) => k !== t)
                              : [...disabledTypes, t]
                            ).join('|'),
                          })
                        }
                        className={cn(
                          'rounded-md px-2.5 py-1.5 text-xs',
                          on
                            ? 'tone tone-red line-through'
                            : 'ring-1 ring-border ring-inset hover:bg-muted',
                        )}
                      >
                        {typeLabel(t)}
                      </button>
                    )
                  })}
                </div>
                <Input
                  id="drop-types"
                  value={form.types}
                  placeholder="协议标识，例如 http|socks5"
                  onChange={(e) => patch({ types: e.target.value })}
                />
              </Field>
              <section className="grid gap-3 border-t pt-4">
                <div className="grid grid-cols-2 gap-3">
                  {(['prefix', 'suffix'] as const).map((k) => (
                    <Field key={k} label={k === 'prefix' ? '名称前缀' : '名称后缀'} htmlFor={k}>
                      <Input
                        id={k}
                        value={form[k]}
                        onChange={(e) => patch({ [k]: e.target.value })}
                      />
                    </Field>
                  ))}
                </div>
                <RenameRules value={form.rename} onChange={(rename) => patch({ rename })} />
              </section>
              <details className="border-t pt-4">
                <summary className="cursor-pointer text-sm font-medium">节点参数</summary>
                <div className="mt-4">
                  <ForcedSettings
                    value={form.set}
                    onChange={(key, on) => patch({ set: { [key]: on } })}
                  />
                </div>
              </details>
            </div>
          </div>
          {/* Keep both panels measurable on mobile so the virtual list retains its scroll offset. */}
          <aside
            className={cn(
              'min-h-0 min-w-0 px-4 pb-4 max-md:col-start-1 max-md:row-start-1 md:border-l md:bg-muted/25 md:pt-4',
              panel !== 'preview' && 'max-md:invisible',
            )}
          >
            <NodeComparison
              from="原始节点名"
              nodes={nodes}
              busy={busy}
              message={
                error ||
                state?.error ||
                (problems.length > 0 && <ProblemNotice problems={problems} />)
              }
              selection={{
                excluded: (n) => excluded.has(exactPattern(n)),
                toggle: (n) => patch({ exclude: togglePattern(form.exclude, exactPattern(n)) }),
              }}
            />
          </aside>
        </div>
      </SheetLayout>
    </SheetContent>
  )
}
