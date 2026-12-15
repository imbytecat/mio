import { useMutation } from '@tanstack/react-query'
import {
  AlertCircleIcon,
  AlertTriangleIcon,
  ArrowRightIcon,
  ChevronRightIcon,
  RocketIcon,
} from 'lucide-react'
import { useEffect, useState } from 'react'
import { toast } from 'sonner'
import { navigate } from 'wouter/use-browser-location'
import { isMap } from 'yaml'
import { create } from 'zustand'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/misc'
import { api, ApiError, errorMessage } from '@/lib/api'
import { request, type Intent } from '@/lib/intent'
import { queryClient } from '@/lib/query'
import type { Diagnostic, ProfileInfo } from '@/lib/types'
import { cn } from '@/lib/utils'
import { seqOf, str } from '@/lib/yaml'
import { docOf, flush, markPublished, useEditor } from '@/store/editor'

import { CodeEditor } from './code-editor'

export const usePublish = create<{ open: boolean; setOpen: (open: boolean) => void }>((set) => ({
  open: false,
  setOpen: (open) => set({ open }),
}))

/** Where a diagnostic lives in the panel. */
export function locate(profileId: string, d: Diagnostic): { href: string; intent?: Intent } {
  const base = `/p/${profileId}`
  const [key, a] = d.path
  switch (key) {
    case 'rules':
      return typeof a === 'number'
        ? { href: `${base}/rules`, intent: { kind: 'rule', index: a } }
        : { href: `${base}/rules` }
    case 'sub-rules':
      return { href: `${base}/rules` }
    case 'rule-providers':
      return {
        href: `${base}/rules`,
        ...(typeof a === 'string' ? { intent: { kind: 'rule-provider', name: a } } : {}),
      }
    case 'proxy-groups':
      return { href: `${base}/groups` }
    case 'proxy-providers':
      return {
        href: `${base}/proxies`,
        ...(typeof a === 'string' ? { intent: { kind: 'proxy-provider', name: a } } : {}),
      }
    case 'proxies':
      return { href: `${base}/proxies` }
    case 'dns':
      return { href: `${base}/dns` }
  }
  return d.line
    ? { href: `${base}/yaml`, intent: { kind: 'line', line: d.line } }
    : { href: `${base}/yaml` }
}

export function goTo(profileId: string, d: Diagnostic) {
  const { href, intent } = locate(profileId, d)
  navigate(href)
  const [key, index] = d.path
  if ((key === 'proxy-groups' || key === 'proxies') && typeof index === 'number') {
    const item = seqOf(docOf(useEditor.getState().text), key)?.items[index]
    const name = isMap(item) ? str(item.get('name')) : ''
    if (name) {
      request(key === 'proxy-groups' ? { kind: 'group', name } : { kind: 'proxy', name })
      return
    }
  }
  if (intent) request(intent)
}

export function DiagnosticList({
  items,
  onPick,
}: {
  items: Diagnostic[]
  onPick?: (d: Diagnostic) => void
}) {
  return (
    <ul className="grid gap-1">
      {items.map((d, i) => (
        <li key={i}>
          <button
            type="button"
            onClick={() => onPick?.(d)}
            className="group flex w-full items-start gap-2 rounded-md px-2 py-1.5 text-left text-sm hover:bg-accent/60"
          >
            {d.level === 'error' ? (
              <AlertCircleIcon className="mt-0.5 size-4 shrink-0 text-destructive" />
            ) : (
              <AlertTriangleIcon className="mt-0.5 size-4 shrink-0 text-warning" />
            )}
            <span className="flex-1">{d.message}</span>
            {d.line ? (
              <span className="text-xs text-muted-foreground tabular">第 {d.line} 行</span>
            ) : null}
            <ArrowRightIcon className="mt-0.5 size-3.5 shrink-0 text-muted-foreground opacity-0 group-hover:opacity-100" />
          </button>
        </li>
      ))}
    </ul>
  )
}

export function PublishDialog() {
  const { open, setOpen } = usePublish()
  const profileId = useEditor((s) => s.profileId)
  const text = useEditor((s) => s.text)
  const published = useEditor((s) => s.published)
  const publishedNumber = useEditor((s) => s.publishedNumber)
  const inspection = useEditor((s) => s.inspection)
  const [ready, setReady] = useState(false)
  const [note, setNote] = useState('')

  useEffect(() => {
    if (!open) return
    setReady(false)
    setNote('')
    void flush().then(() => setReady(true))
  }, [open])

  const diagnostics = inspection?.diagnostics ?? []
  const errors = diagnostics.filter((d) => d.level === 'error')
  const warnings = diagnostics.filter((d) => d.level === 'warning')
  const unchanged = publishedNumber !== null && text === published

  const publish = useMutation({
    mutationFn: async () => {
      if (!(await flush())) throw new Error('草稿还没有保存，请稍后再试')
      const { profileId: id, rev, text: body } = useEditor.getState()
      return { version: await api.publish(id!, rev, note), body }
    },
    onSuccess: ({ version, body }) => {
      markPublished(body, version.number, version.created)
      setOpen(false)
      const profiles = queryClient.getQueryData<ProfileInfo[]>(['profiles'])
      const links = profiles?.find((p) => p.id === profileId)?.links ?? 0
      toast.success(`已发布第 ${version.number} 版`, {
        description:
          links > 0
            ? '设备下次更新订阅时会拿到新配置。'
            : '还没有订阅链接，创建一个即可导入到客户端。',
        ...(links === 0
          ? { action: { label: '创建链接', onClick: () => navigate(`/p/${profileId}/links`) } }
          : {}),
      })
    },
    onError: (err) => {
      if (err instanceof ApiError && err.status === 422) {
        toast.error(err.message)
        return
      }
      toast.error(errorMessage(err))
    },
  })

  const pick = (d: Diagnostic) => {
    if (!profileId) return
    setOpen(false)
    goTo(profileId, d)
  }

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogContent className="flex max-h-[min(88dvh,900px)] max-w-3xl flex-col gap-0 overflow-hidden p-0">
        <DialogHeader className="border-b px-5 py-4">
          <DialogTitle>
            {publishedNumber === null ? '首次发布' : `发布第 ${publishedNumber + 1} 版`}
          </DialogTitle>
          <DialogDescription>
            发布后，使用订阅链接的设备会在下次更新时拿到这份配置。草稿可以随时继续修改，不影响已发布的版本。
          </DialogDescription>
        </DialogHeader>
        {!ready ? (
          <div className="flex items-center justify-center gap-2 py-16 text-sm text-muted-foreground">
            <Spinner />
            正在保存草稿并检查…
          </div>
        ) : (
          <>
            <div className="min-h-0 flex-1 overflow-y-auto">
              {errors.length > 0 && (
                <div className="border-b bg-destructive/5 px-4 py-3">
                  <p className="mb-1.5 px-2 text-sm font-medium text-destructive">
                    有 {errors.length} 个错误，Mihomo 会拒绝这份配置，修正后才能发布
                  </p>
                  <DiagnosticList items={errors} onPick={pick} />
                </div>
              )}
              {warnings.length > 0 && (
                <details
                  className="group border-b px-4 py-3"
                  open={errors.length === 0 && warnings.length <= 3}
                >
                  <summary className="flex cursor-pointer list-none items-center gap-1.5 px-2 text-sm font-medium text-muted-foreground select-none hover:text-foreground [&::-webkit-details-marker]:hidden">
                    <ChevronRightIcon className="size-3.5 transition-transform group-open:rotate-90" />
                    {warnings.length} 个提醒（不影响发布）
                  </summary>
                  <div className="mt-1.5">
                    <DiagnosticList items={warnings} onPick={pick} />
                  </div>
                </details>
              )}
              <div className="px-5 pt-3 pb-1 text-xs font-medium text-muted-foreground">
                {publishedNumber === null
                  ? '完整配置'
                  : unchanged
                    ? '与已发布的版本相同'
                    : `相对第 ${publishedNumber} 版的改动`}
              </div>
              <div
                className={cn(
                  'mx-5 mb-4 overflow-hidden rounded-lg border',
                  unchanged ? 'h-24' : 'h-[46dvh]',
                )}
              >
                <CodeEditor
                  value={text}
                  original={publishedNumber === null ? undefined : published}
                  readOnly
                />
              </div>
            </div>
            <form
              className="flex items-center gap-2 border-t px-5 py-3"
              onSubmit={(e) => {
                e.preventDefault()
                if (errors.length === 0 && !unchanged) publish.mutate()
              }}
            >
              <Input
                value={note}
                onChange={(e) => setNote(e.target.value)}
                placeholder="版本说明（可选），例如：新增 Netflix 分流"
                maxLength={200}
                className="flex-1"
                autoFocus
              />
              <Button type="submit" disabled={errors.length > 0 || unchanged || publish.isPending}>
                {publish.isPending ? (
                  <Spinner className="text-primary-foreground" />
                ) : (
                  <RocketIcon />
                )}
                发布
              </Button>
            </form>
          </>
        )}
      </DialogContent>
    </Dialog>
  )
}
