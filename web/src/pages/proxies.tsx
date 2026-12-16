import { useQuery } from '@tanstack/react-query'
import { AlertCircleIcon, PlusIcon, ServerIcon } from 'lucide-react'
import { useMemo, useRef, useState } from 'react'
import { Link } from 'wouter'

import { AdoptBanner } from '@/components/adopt-banner'
import { providersOf } from '@/components/library/model'
import { SourceSheet } from '@/components/library/source-sheet'
import { ALL, AllNodes, providerSource, type SourceFilter } from '@/components/proxies/all-nodes'
import { reveal } from '@/components/proxies/helpers'
import { ProfileSources, takeSource } from '@/components/proxies/providers'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { Card, Empty } from '@/components/ui/misc'
import { api } from '@/lib/api'
import { useIntentOf } from '@/lib/intent'
import type { Source } from '@/lib/types'
import { namedItems } from '@/lib/yaml'
import { docOf, useDoc, useEditor, useSyntaxError } from '@/store/editor'

const selector = (attr: string, name: string) => `[${attr}="${globalThis.CSS.escape(name)}"]`

/** The sheet: a source to edit, or null to add one, and what becomes of it here once saved. */
interface SheetState {
  source: Source | null
  after?: (saved: Source) => string | undefined
}

export function ProxiesPage() {
  const doc = useDoc()
  const syntax = useSyntaxError()
  const library = useQuery({ queryKey: ['sources'], queryFn: api.sources })
  const [picking, setPicking] = useState(false)
  const [sheet, setSheet] = useState<SheetState | null>(null)
  const [source, setSource] = useState<SourceFilter>(ALL)
  const [query, setQuery] = useState('')
  const allRef = useRef<HTMLDivElement>(null)

  const providers = useMemo(() => providersOf(doc), [doc])
  const empty =
    library.isSuccess &&
    library.data.length === 0 &&
    providers.length === 0 &&
    namedItems(doc, 'proxies').length === 0

  // What is added here is used here, unless it already is.
  const take = (src: Source) =>
    providersOf(docOf(useEditor.getState().text)).some((p) => p.id === src.id)
      ? undefined
      : takeSource(src)
  const add = (after: (saved: Source) => string | undefined = take) =>
    setSheet({ source: null, after })
  const showNodes = (name: string) => {
    setSource(providerSource(name))
    setQuery('')
    requestAnimationFrame(() =>
      allRef.current?.scrollIntoView({ block: 'start', behavior: 'smooth' }),
    )
  }
  useIntentOf('add-nodes', () => (library.data?.length === 0 ? add() : setPicking(true)))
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
    <div className="mx-auto grid max-w-4xl grid-cols-1 gap-7 px-4 py-6 md:px-6">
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
      {!syntax && <AdoptBanner scope="nodes" />}

      {empty && !picking ? (
        <Card className="shadow-none">
          <Empty
            icon={<ServerIcon />}
            title="还没有节点"
            action={
              <Button size="sm" onClick={() => add()}>
                <PlusIcon />
                添加节点
              </Button>
            }
          >
            订阅、分享链接或手动添加
          </Empty>
        </Card>
      ) : (
        <>
          <ProfileSources
            onAdd={add}
            picking={picking}
            onPicking={setPicking}
            onShowNodes={showNodes}
          />
          {(providers.length > 0 || namedItems(doc, 'proxies').length > 0) && (
            <div ref={allRef} className="scroll-mt-4">
              <AllNodes
                source={
                  source !== ALL &&
                  !providers.some((p) => providerSource(p.name) === source) &&
                  source !== 'loose'
                    ? ALL
                    : source
                }
                onSource={setSource}
                query={query}
                onQuery={setQuery}
              />
            </div>
          )}
        </>
      )}

      <Dialog open={sheet !== null} onOpenChange={(open) => !open && close()}>
        {sheet && (
          <SourceSheet
            useAfter
            key={sheet.source?.id ?? '+'}
            source={sheet.source}
            onDone={close}
            onSaved={(src) => sheet.after?.(src)}
          />
        )}
      </Dialog>
    </div>
  )
}
