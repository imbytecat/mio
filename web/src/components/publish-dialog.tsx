import { useMutation, useQuery } from '@tanstack/react-query'
import { ChevronRightIcon, RocketIcon } from 'lucide-react'
import { useEffect, useState } from 'react'
import { toast } from 'sonner'
import { navigate } from 'wouter/use-browser-location'
import { create } from 'zustand'

import { Awaiting } from '@/components/ui/awaiting'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  useHold,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/misc'
import { api, draftConflict, publishDiagnostics } from '@/lib/api'
import { complain } from '@/lib/complain'
import { seqOf } from '@/lib/config'
import { request } from '@/lib/intent'
import { queries, queryClient } from '@/lib/query'
import { activeRules, readRules } from '@/lib/rules'
import type { Diagnostic } from '@/lib/types'
import { formatCount, quotedFew } from '@/lib/utils'
import { docOf } from '@/lib/yaml/doc'
import { flush, isDirty, markPublished, useEditor, useSyntaxError } from '@/store/editor'

import { Changes } from './changes'
import { CodeEditor } from './code-editor'
import { DiagnosticList, goTo } from './problems'
import { TargetDifferences } from './targets/differences'
import { DraftPreviewButton } from './targets/output-preview'

export const usePublish = create<{ open: boolean; setOpen: (open: boolean) => void }>((set) => ({
  open: false,
  setOpen: (open) => set({ open }),
}))

/** Opens the dialog to publish the draft, or the versions when it is published. */
export function openPublish() {
  // What is being typed in a field counts too, and is taken in when leaving it.
  const field = document.activeElement
  if (field instanceof HTMLElement) {
    field.blur()
    field.focus()
  }
  if (isDirty()) usePublish.setState({ open: true })
  else navigate(`/p/${useEditor.getState().profileId}/history`)
}

export function PublishDialog() {
  const { open, setOpen } = usePublish()
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogContent className="flex max-h-[min(88dvh,900px)] max-w-3xl flex-col gap-0 overflow-hidden p-0">
        <Publish close={() => setOpen(false)} />
      </DialogContent>
    </Dialog>
  )
}

function Publish({ close }: { close: () => void }) {
  const profileId = useEditor((s) => s.profileId)!
  const text = useEditor((s) => s.text)
  const published = useEditor((s) => s.published)
  const publishedNumber = useEditor((s) => s.publishedNumber)
  const underway = useEditor((s) => s.inspection)
  const devices = useQuery(queries.devices(profileId)).data
  const first = publishedNumber === null
  const [settled, setSettled] = useState(false)
  const [note, setNote] = useState('')

  useEffect(() => {
    void flush().then(() => setSettled(true))
  }, [])

  // Finds what publishing would, which waits for every source as well and has
  // to have a file for every client of the profile.
  const found = queries.inspection(text, { profileId, wait: true })
  const check = useQuery({ ...found, enabled: settled, staleTime: 0, gcTime: 0 })
  const inspection = check.data

  const unreadable = useSyntaxError() ?? inspection?.error
  const diagnostics = unreadable ? [unreadable] : (inspection?.diagnostics ?? [])
  const errors = diagnostics.filter((d) => d.level === 'error')
  const warnings = diagnostics.filter((d) => d.level === 'warning')
  const unchanged = !first && text === published
  const waiting = Object.entries({ ...underway?.providers, ...underway?.ruleSets })
    .filter(([, state]) => state.status === 'pending')
    .map(([name]) => name)

  const publish = useMutation({
    mutationFn: async () => {
      if (!(await flush())) throw new Error('草稿尚未保存，请稍后重试')
      const { profileId: id, rev, text: body } = useEditor.getState()
      return { version: await api.publish(id!, rev, note), body, id }
    },
    onSuccess: ({ version, body, id }) => {
      if (id !== useEditor.getState().profileId) return
      markPublished(body, version.number, version.created)
      toast.success('已发布第 ' + version.number + ' 版')
    },
    onError: (err) => {
      const editor = useEditor.getState()
      if (editor.profileId === profileId && editor.text === text) {
        const conflict = draftConflict(err)
        if (conflict) {
          useEditor.setState({ status: 'conflict', conflict })
          close()
          return
        }
        const diagnostics = publishDiagnostics(err)
        if (diagnostics)
          queryClient.setQueryData(found.queryKey, (old) => old && { ...old, diagnostics })
      }
      complain(err)
    },
  })
  useHold(publish.isPending)

  const finish = () => {
    close()
    if (devices?.length !== 0) return
    navigate('/p/' + profileId + '/devices')
    request({ kind: 'add-device' })
  }
  const pick = (d: Diagnostic) => {
    close()
    goTo(d)
  }

  return (
    <>
      <DialogHeader className="border-b px-5 py-4">
        <DialogTitle>{first ? '首次发布' : `发布第 ${publishedNumber + 1} 版`}</DialogTitle>
        <DialogDescription>
          {devices?.length === 0
            ? '发布后即可添加设备。'
            : `${devices ? `${devices.length} 台设备` : '设备'}会在下次更新时获取新版本。`}
        </DialogDescription>
      </DialogHeader>
      {!inspection && check.error ? (
        <Awaiting of={check} className="py-16" />
      ) : !inspection ? (
        <div className="flex items-center justify-center gap-2 py-16 text-sm text-muted-foreground">
          <Spinner />
          {waiting.length > 0 ? `正在下载${quotedFew(waiting, '个来源')}…` : '正在保存草稿并检查…'}
        </div>
      ) : (
        <>
          <div className="min-h-0 flex-1 overflow-y-auto">
            {errors.length > 0 && (
              <div className="border-b bg-destructive/5 px-4 py-3">
                <p className="mb-1.5 px-2 text-sm font-medium text-destructive">
                  检测到 {formatCount(errors.length)} 个错误，请修正后再发布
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
                  {formatCount(warnings.length)} 个警告（不影响发布）
                </summary>
                <div className="mt-1.5">
                  <DiagnosticList items={warnings} onPick={pick} />
                </div>
              </details>
            )}
            <div className="grid gap-3 px-5 py-4">
              <div className="flex min-h-8 items-center justify-between gap-3">
                <p className="text-sm font-medium">
                  {first
                    ? '配置内容'
                    : unchanged
                      ? '没有要发布的更改'
                      : `与第 ${publishedNumber} 版相比`}
                </p>
                <DraftPreviewButton />
              </div>
              {first ? (
                <div className="flex flex-wrap gap-2 text-sm">
                  {[
                    inspection.nodes.length + ' 个节点',
                    Object.keys(inspection.groups).length + ' 个策略组',
                    activeRules(readRules(seqOf(docOf(text), 'rules'))).length + ' 条规则',
                  ].map((value) => (
                    <span className="rounded-lg bg-muted px-3 py-2" key={value}>
                      {value}
                    </span>
                  ))}
                </div>
              ) : (
                <Changes before={published} after={text} />
              )}
              <TargetDifferences targets={inspection.targets ?? []} onOpen={close} />
              {!first && !unchanged && (
                <details className="group min-w-0">
                  <summary className="flex cursor-pointer list-none items-center gap-1 text-xs text-muted-foreground hover:text-foreground [&::-webkit-details-marker]:hidden">
                    <ChevronRightIcon className="size-3.5 group-open:rotate-90" />
                    查看 YAML 差异
                  </summary>
                  <div className="mt-3 h-[40dvh] overflow-hidden rounded-lg border">
                    <CodeEditor label="修改内容" value={text} original={published} readOnly />
                  </div>
                </details>
              )}
            </div>
          </div>
          <form
            className="flex items-center gap-2 border-t px-5 py-3"
            onSubmit={(e) => {
              e.preventDefault()
              if (errors.length === 0 && !unchanged)
                publish.mutate(undefined, { onSuccess: finish })
            }}
          >
            <Input
              value={note}
              onChange={(e) => setNote(e.target.value)}
              aria-label="版本说明"
              placeholder="版本说明（可选）"
              maxLength={200}
              className="flex-1"
              autoFocus
            />
            <Button
              type="submit"
              pending={publish.isPending}
              disabled={errors.length > 0 || unchanged}
            >
              <RocketIcon />
              {devices?.length === 0 ? '发布并添加设备' : '发布'}
            </Button>
          </form>
        </>
      )}
    </>
  )
}
