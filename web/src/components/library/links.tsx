// Links to subscriptions in the box that takes everything: what there is to
// say of one of them, and a list of several.
import { XIcon } from 'lucide-react'

import { Button } from '@/components/ui/button'
import type { Source, SourceSpec } from '@/lib/types'

import { blankForm, named, specOf, type SourceForm } from './model'
import { RowButton } from './node-list'
import { PreviewLine } from './preview'
import { downloadHint, isForeign } from './subscription'
import { errorOf, usePreviews, type Preview } from './use-preview'

/** What came of a link, and what to do when that is nothing. */
export function LinkStatus({
  spec,
  preview,
  twin,
  onScript,
  onDownload,
}: {
  spec: SourceSpec
  preview: Preview
  /** The library has it already. */
  twin: Source | undefined
  /** Has a script look for the nodes in what is there instead. */
  onScript: () => void
  /** Opens the settings of the download. */
  onDownload: () => void
}) {
  const error = errorOf(preview)
  const advice = downloadHint(error, spec, false)
  const help = isForeign(error)
    ? { label: '使用脚本提取节点', run: onScript }
    : advice?.includes('下载设置') && { label: '打开下载设置', run: onDownload }
  return (
    <div className="grid grid-cols-1 gap-1 text-xs leading-relaxed text-muted-foreground">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
        <p role="status" className="min-w-0 wrap-anywhere">
          <PreviewLine spec={spec} preview={preview} />
        </p>
        {help && (
          <Button size="xs" variant="outline" className="text-foreground" onClick={help.run}>
            {help.label}
          </Button>
        )}
      </div>
      {twin && <p className="text-warning">节点库中已有此订阅：“{twin.name}”</p>}
    </div>
  )
}

/** One of several subscriptions to add at once. */
export interface Link {
  form: SourceForm
  /** The library has it already, so it stays out. */
  twin: Source | undefined
  preview: Preview
}

const UNASKED: Preview = { data: null, error: null, busy: false }

/** What there is to add for several links, with names that tell them apart. */
export function useLinks(urls: string[], library: Source[], notices: string): Link[] {
  const blank = blankForm('subscription', notices)
  const links = urls.map((url) => ({
    form: { ...blank, url },
    twin: library.find((source) => source.url === url),
  }))
  const asked = links.filter(({ twin }) => !twin)
  const previews = usePreviews(asked.map(({ form }) => specOf(form)))
  const names = library.map(({ name }) => name)
  return links.map((link) => {
    if (link.twin) return { ...link, preview: UNASKED }
    const preview = previews[asked.indexOf(link)]!
    const form = named(link.form, names, preview.data?.title)
    names.push(form.name)
    return { ...link, form, preview }
  })
}

export function LinkList({ links, onRemove }: { links: Link[]; onRemove: (url: string) => void }) {
  return (
    <ul className="max-h-96 divide-y overflow-y-auto rounded-lg border">
      {links.map(({ form, twin, preview }) => {
        const name = twin?.name ?? form.name
        return (
          <li key={form.url} className="flex items-center gap-1 bg-card py-1.5 pr-1.5 pl-3">
            <span className="grid min-w-0 flex-1 gap-0.5" title={form.url}>
              <span className="truncate text-sm">{name}</span>
              <span className="text-xs leading-relaxed wrap-anywhere text-muted-foreground">
                {twin ? (
                  '已在节点库中，不会重复添加'
                ) : (
                  <PreviewLine spec={specOf(form)} preview={preview} />
                )}
              </span>
            </span>
            <RowButton icon={XIcon} does="移除" name={name} onClick={() => onRemove(form.url)} />
          </li>
        )
      })}
    </ul>
  )
}
