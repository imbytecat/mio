import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { PlusIcon, RotateCcwIcon, Trash2Icon } from 'lucide-react'
import { useMemo, useState } from 'react'
import { toast } from 'sonner'

import { SETTABLE, type Provider } from '@/components/library/model'
import { NodeComparison } from '@/components/library/node-comparison'
import { RegionChips, patternParts, togglePattern } from '@/components/region-chips'
import { Button } from '@/components/ui/button'
import { SheetContent, SheetLayout } from '@/components/ui/dialog'
import { Field, Input } from '@/components/ui/input'
import { Segmented, Select } from '@/components/ui/menu'
import { api, errorMessage } from '@/lib/api'
import { useDebounced } from '@/lib/use-debounced'
import { cn } from '@/lib/utils'
import { edit } from '@/lib/yaml'
import { apply, useEditor } from '@/store/editor'

import { typeLabel } from './helpers'
import { exactPattern, refinement, setRefinement, type Refinement } from './refinement'
import { Problems } from './section'

export function RefineSheet({ provider, onDone }: { provider: Provider; onDone: () => void }) {
  const name = provider.name
  const text = useEditor((s) => s.text)
  const profile = useEditor((s) => s.name)
  const [form, setForm] = useState(() => refinement(provider))
  const change = (v: Partial<Refinement>) => setForm((f) => ({ ...f, ...v }))
  const next = useMemo(() => edit(text, (d) => setRefinement(d, name, form)), [text, name, form])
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
  const protocols = [
    ...new Set([
      ...nodes.map((n) => n.type.toLowerCase()),
      ...form.types.toLowerCase().split('|').filter(Boolean),
    ]),
  ].sort()
  const disabledTypes = form.types.toLowerCase().split('|').filter(Boolean)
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
  const error = preview.error ? errorMessage(preview.error) : preview.data?.error
  const incomplete = form.rename.some((r) => !r.pattern && r.target)
  const save = () => {
    if (!apply((d) => setRefinement(d, name, form), '调整 ' + name + ' 的节点')) return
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
              onClick={() => setForm(refinement())}
            >
              <RotateCcwIcon />
              恢复默认
            </Button>
            <Button variant="outline" onClick={onDone}>
              取消
            </Button>
            <Button
              disabled={
                busy || !next || !!error || incomplete || problems.some((p) => p.level === 'error')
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
              <Problems items={problems} />
              <Field label="保留节点" htmlFor="keep-pattern">
                <Input
                  id="keep-pattern"
                  type="search"
                  value={form.filter}
                  placeholder="正则表达式，留空保留全部"
                  onChange={(e) => change({ filter: e.target.value })}
                />
                <RegionChips value={form.filter} onChange={(filter) => change({ filter })} />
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
                        change({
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
                  onChange={(e) => change({ exclude: e.target.value })}
                />
                <RegionChips
                  exclude
                  value={form.exclude}
                  onChange={(exclude) => change({ exclude })}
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
                          change({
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
                  onChange={(e) => change({ types: e.target.value })}
                />
              </Field>
              <section className="grid gap-3 border-t pt-4">
                <div className="grid grid-cols-2 gap-3">
                  {(['prefix', 'suffix'] as const).map((k) => (
                    <Field key={k} label={k === 'prefix' ? '名称前缀' : '名称后缀'} htmlFor={k}>
                      <Input
                        id={k}
                        value={form[k]}
                        onChange={(e) => change({ [k]: e.target.value })}
                      />
                    </Field>
                  ))}
                </div>
                {form.rename.map((r, i) => (
                  <div key={i} className="flex items-center gap-2">
                    {(['pattern', 'target'] as const).map((k) => (
                      <Input
                        key={k}
                        aria-label={k === 'pattern' ? '查找' : '替换为'}
                        placeholder={k === 'pattern' ? '正则表达式' : '替换为，留空删除'}
                        value={r[k]}
                        onChange={(e) =>
                          change({
                            rename: form.rename.map((old, at) =>
                              at === i ? { ...old, [k]: e.target.value } : old,
                            ),
                          })
                        }
                      />
                    ))}
                    <Button
                      size="icon-sm"
                      variant="ghost"
                      aria-label="删除重命名规则"
                      onClick={() => change({ rename: form.rename.filter((_, at) => at !== i) })}
                    >
                      <Trash2Icon />
                    </Button>
                  </div>
                ))}
                {incomplete && <p className="text-xs text-destructive">请填写查找表达式</p>}
                <Button
                  size="sm"
                  variant="outline"
                  className="justify-self-start"
                  onClick={() => change({ rename: [...form.rename, { pattern: '', target: '' }] })}
                >
                  <PlusIcon />
                  添加重命名规则
                </Button>
              </section>
              <details className="border-t pt-4">
                <summary className="cursor-pointer text-sm font-medium">节点参数</summary>
                <section className="mt-4 grid gap-4">
                  {SETTABLE.map(({ key, label, hint }) => (
                    <div key={key} className="flex items-center justify-between gap-4">
                      <div className="grid gap-1 text-sm">
                        {label}
                        <span className="text-xs text-muted-foreground">{hint}</span>
                      </div>
                      <Select
                        className="w-28 shrink-0"
                        size="sm"
                        aria-label={label}
                        options={[
                          { value: 'keep', label: '继承' },
                          { value: 'on', label: '开启' },
                          { value: 'off', label: '关闭' },
                        ]}
                        value={form.set[key] === undefined ? 'keep' : form.set[key] ? 'on' : 'off'}
                        onChange={(v) => {
                          const set = { ...form.set }
                          if (v === 'keep') delete set[key]
                          else set[key] = v === 'on'
                          change({ set })
                        }}
                      />
                    </div>
                  ))}
                </section>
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
                error || state?.error || (problems.length ? <Problems items={problems} /> : null)
              }
              selection={{
                excluded: (n) => excluded.has(exactPattern(n)),
                toggle: (n) => change({ exclude: togglePattern(form.exclude, exactPattern(n)) }),
              }}
            />
          </aside>
        </div>
      </SheetLayout>
    </SheetContent>
  )
}
