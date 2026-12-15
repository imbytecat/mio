import { useQuery } from '@tanstack/react-query'
import {
  AlertCircleIcon,
  ClipboardPasteIcon,
  LibraryBigIcon,
  PencilLineIcon,
  PlusIcon,
  ServerIcon,
  SquareCodeIcon,
} from 'lucide-react'
import { useMemo, useRef, useState } from 'react'
import { Link } from 'wouter'
import { navigate } from 'wouter/use-browser-location'

import { providersOf } from '@/components/library/model'
import { LibraryPicker, unused } from '@/components/library/picker'
import { SourceSheet, type SheetTarget, type Start } from '@/components/library/source-sheet'
import { ALL, AllNodes, providerSource, type SourceFilter } from '@/components/proxies/all-nodes'
import { reveal } from '@/components/proxies/helpers'
import { ProfileSources } from '@/components/proxies/providers'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { Card, Empty } from '@/components/ui/misc'
import { api } from '@/lib/api'
import { request, useIntentOf } from '@/lib/intent'
import type { SourceKind } from '@/lib/types'
import { lineOf, namedItems, seqOf } from '@/lib/yaml'
import { docOf, useDoc, useEditor, useSyntaxError } from '@/store/editor'

const selector = (attr: string, name: string) => `[${attr}="${globalThis.CSS.escape(name)}"]`

export function ProxiesPage() {
  const doc = useDoc()
  const syntax = useSyntaxError()
  const profileId = useEditor((s) => s.profileId)
  const library = useQuery({ queryKey: ['sources'], queryFn: api.sources })
  const [sheet, setSheet] = useState<SheetTarget | null>(null)
  const [picking, setPicking] = useState(false)
  const [source, setSource] = useState<SourceFilter>(ALL)
  const [query, setQuery] = useState('')
  const allRef = useRef<HTMLDivElement>(null)

  const providers = useMemo(() => providersOf(doc), [doc])
  const loose = namedItems(doc, 'proxies').length
  const empty = providers.length === 0 && loose === 0
  const used = useMemo(
    () => new Set(providers.flatMap((p) => (p.kind === 'library' ? [p.id] : []))),
    [providers],
  )
  const choices = unused(library.data, used)

  const add = (kind: SourceKind, start?: Start, url?: string) =>
    setSheet({
      source: null,
      kind,
      provider: null,
      ...(start ? { start } : {}),
      ...(url ? { url } : {}),
    })
  // A provider without a source gets a new one under its name, so what is
  // left to do is the link or the nodes.
  const fill = (provider: string, kind: SourceKind, url?: string) =>
    setSheet({
      source: null,
      kind,
      provider,
      ...(kind === 'nodes' ? { start: 'paste' as const } : {}),
      ...(url ? { url } : {}),
    })
  const showNodes = (name: string) => {
    setSource(providerSource(name))
    setQuery('')
    requestAnimationFrame(() =>
      allRef.current?.scrollIntoView({ block: 'start', behavior: 'smooth' }),
    )
  }
  const editSet = (name: string) => {
    const p = providers.find((x) => x.name === name)
    const src = p?.kind === 'library' ? library.data?.find((s) => s.id === p.id) : undefined
    if (src) setSheet({ source: src, kind: src.kind, provider: name })
  }

  useIntentOf('add-subscription', () => add('subscription'))
  useIntentOf('proxy-provider', (i) => reveal(selector('data-provider', i.name)))
  useIntentOf('proxy', (i) => {
    setSource(ALL)
    setQuery(i.name)
    requestAnimationFrame(() =>
      allRef.current?.scrollIntoView({ block: 'start', behavior: 'smooth' }),
    )
  })

  const close = () => setSheet(null)

  return (
    <div className="mx-auto grid max-w-5xl gap-10 px-4 py-4 md:px-6">
      {syntax && (
        <div className="flex items-center gap-2 rounded-lg border border-destructive/30 bg-destructive/5 px-3 py-2 text-sm">
          <AlertCircleIcon className="size-4 shrink-0 text-destructive" />
          <span className="min-w-0 flex-1 truncate">
            YAML 有语法错误，节点暂时不能在这里修改：{syntax}
          </span>
          <Button asChild size="xs" variant="outline">
            <Link href="/yaml">去修复</Link>
          </Button>
        </div>
      )}

      {empty ? (
        <Card className="shadow-none">
          <Empty
            icon={<ServerIcon />}
            title="还没有节点"
            action={
              <div className="flex flex-wrap justify-center gap-2">
                <Button size="sm" onClick={() => add('subscription')}>
                  <PlusIcon />
                  添加订阅
                </Button>
                {choices.length > 0 && (
                  <Button size="sm" variant="outline" onClick={() => setPicking(true)}>
                    <LibraryBigIcon />
                    从订阅库添加
                  </Button>
                )}
                <Button size="sm" variant="outline" onClick={() => add('nodes', 'paste')}>
                  <ClipboardPasteIcon />
                  粘贴分享链接
                </Button>
                <Button size="sm" variant="outline" onClick={() => add('nodes', 'write')}>
                  <PencilLineIcon />
                  手动填写
                </Button>
              </div>
            }
          >
            有机场的订阅链接就添加订阅，节点会跟着机场自动更新。自建的服务器或单独买的线路，粘贴
            vmess://、ss:// 之类的分享链接，或者手动填写。
            {choices.length > 0 && '其他配置用过的订阅在订阅库里，可以直接选用。'}
          </Empty>
        </Card>
      ) : (
        <>
          <ProfileSources
            onAdd={add}
            onEdit={(provider, src, start) =>
              setSheet({ source: src, kind: src.kind, provider, ...(start ? { start } : {}) })
            }
            onFill={fill}
            onShowNodes={showNodes}
            onPick={choices.length > 0 ? () => setPicking(true) : null}
          />
          {loose > 0 && (
            <div className="-mt-4 flex flex-wrap items-center justify-between gap-3 rounded-xl border px-4 py-3 text-sm text-muted-foreground">
              <span>
                另有 {loose} 个节点直接写在 proxies 里，在下面的「全部节点」里能看到，修改请到 YAML
                页。
              </span>
              <Button
                size="sm"
                variant="outline"
                onClick={() => {
                  const text = useEditor.getState().text
                  const line = lineOf(text, seqOf(docOf(text), 'proxies'))
                  navigate(`/p/${profileId}/yaml`)
                  if (line) request({ kind: 'line', line })
                }}
              >
                <SquareCodeIcon />
                在 YAML 中查看
              </Button>
            </div>
          )}
          <div ref={allRef} className="scroll-mt-4">
            <AllNodes
              source={source}
              onSource={setSource}
              query={query}
              onQuery={setQuery}
              onEditSet={editSet}
            />
          </div>
        </>
      )}

      <Dialog open={sheet !== null} onOpenChange={(open) => !open && close()}>
        {sheet && (
          <SourceSheet
            key={`${sheet.kind}:${sheet.source?.id ?? '+'}:${sheet.provider ?? ''}:${sheet.url ?? ''}:${sheet.start ?? ''}`}
            target={sheet}
            onDone={close}
            onSubscribe={(url) =>
              !sheet.source && sheet.provider
                ? fill(sheet.provider, 'subscription', url)
                : add('subscription', undefined, url)
            }
          />
        )}
      </Dialog>
      {picking && <LibraryPicker sources={choices} onClose={() => setPicking(false)} />}
    </div>
  )
}
