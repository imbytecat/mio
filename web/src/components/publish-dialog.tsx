import { useMutation, useQuery } from '@tanstack/react-query'
import { ChevronRightIcon, RocketIcon } from 'lucide-react'
import { useEffect, useState } from 'react'
import { toast } from 'sonner'
import { navigate } from 'wouter/use-browser-location'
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
import { api, draftConflict, publishDiagnostics, errorMessage } from '@/lib/api'
import { request } from '@/lib/intent'
import { queries } from '@/lib/query'
import { activeRules, readRules } from '@/lib/rules'
import type { Diagnostic } from '@/lib/types'
import { seqOf } from '@/lib/yaml'
import { docOf, flush, markPublished, useEditor } from '@/store/editor'

import { Changes } from './changes'
import { CodeEditor } from './code-editor'
import { FormatDifferences } from './distribution/differences'
import { DraftPreviewButton } from './distribution/output-preview'
import { DiagnosticList, goTo } from './problems'

export const usePublish = create<{ open: boolean; setOpen: (open: boolean) => void }>((set) => ({
  open: false,
  setOpen: (open) => set({ open }),
}))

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
  const inspection = useEditor((s) => s.inspection)
  const links = useQuery(queries.links(profileId))
  const [ready, setReady] = useState(false)
  const [note, setNote] = useState('')

  useEffect(() => {
    void flush().then(() => setReady(true))
  }, [])

  const diagnostics = inspection?.diagnostics ?? []
  const errors = diagnostics.filter((d) => d.level === 'error')
  const warnings = diagnostics.filter((d) => d.level === 'warning')
  const unchanged = publishedNumber !== null && text === published

  const publish = useMutation({
    mutationFn: async () => {
      if (!(await flush())) throw new Error('草稿尚未保存，请稍后重试')
      const { profileId: id, rev, text: body } = useEditor.getState()
      return { version: await api.publish(id!, rev, note), body, id }
    },
    onSuccess: ({ version, body, id }) => {
      if (id !== useEditor.getState().profileId) return
      markPublished(body, version.number, version.created)
      close()
      toast.success('已发布第 ' + version.number + ' 版')
      if (links.data?.length === 0) {
        navigate('/p/' + profileId + '/links')
        request({ kind: 'add-link' })
      }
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
        if (diagnostics && editor.inspection) {
          useEditor.setState({ inspection: { ...editor.inspection, diagnostics } })
        }
      }
      toast.error(errorMessage(err))
    },
  })

  const pick = (d: Diagnostic) => {
    close()
    goTo(d)
  }

  return (
    <>
      <DialogHeader className="border-b px-5 py-4">
        <DialogTitle>
          {publishedNumber === null ? '首次发布' : `发布第 ${publishedNumber + 1} 版`}
        </DialogTitle>
        <DialogDescription>
          {links.data?.length === 0
            ? '发布后即可添加设备。'
            : (links.data ? links.data.length + ' 个设备链接' : '设备') +
              '将在下次更新时获取新版本。'}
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
                  检测到 {errors.length} 个错误，请修正后再发布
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
                  {warnings.length} 个警告（不影响发布）
                </summary>
                <div className="mt-1.5">
                  <DiagnosticList items={warnings} onPick={pick} />
                </div>
              </details>
            )}
            <div className="grid gap-3 px-5 py-4">
              <p className="text-sm font-medium">
                {publishedNumber === null
                  ? '配置内容'
                  : unchanged
                    ? '暂无待发布的更改'
                    : '相对第 ' + publishedNumber + ' 版'}
              </p>
              {publishedNumber === null && inspection ? (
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
              <FormatDifferences onOpen={close} />
              <div className="justify-self-start">
                <DraftPreviewButton />
              </div>
              <details className="group min-w-0">
                <summary className="flex cursor-pointer list-none items-center gap-1 text-xs text-muted-foreground hover:text-foreground">
                  <ChevronRightIcon className="size-3.5 group-open:rotate-90" />
                  {publishedNumber === null ? '查看完整 YAML' : '查看 YAML 差异'}
                </summary>
                <div className="mt-3 h-[40dvh] overflow-hidden rounded-lg border">
                  <CodeEditor
                    value={text}
                    original={publishedNumber === null ? undefined : published}
                    readOnly
                  />
                </div>
              </details>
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
              placeholder="版本说明（可选）"
              maxLength={200}
              className="flex-1"
              autoFocus
            />
            <Button type="submit" disabled={errors.length > 0 || unchanged || publish.isPending}>
              {publish.isPending ? <Spinner className="text-primary-foreground" /> : <RocketIcon />}
              {links.data?.length === 0 ? '发布并添加设备' : '发布'}
            </Button>
          </form>
        </>
      )}
    </>
  )
}
