import { useQuery } from '@tanstack/react-query'
import { PlusIcon, ServerIcon } from 'lucide-react'
import { useMemo, useRef, useState } from 'react'

import { AdoptBanner } from '@/components/adopt-banner'
import { providersOf } from '@/components/library/model'
import { SourceSheet } from '@/components/library/source-sheet'
import { ALL, AllNodes, providerSource, type SourceFilter } from '@/components/proxies/all-nodes'
import { ProfileSources, takeSource } from '@/components/proxies/providers'
import { SyntaxBanner } from '@/components/syntax-banner'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { Card, Empty } from '@/components/ui/misc'
import { reveal, shownAs, useIntentOf } from '@/lib/intent'
import { queries } from '@/lib/query'
import type { Source } from '@/lib/types'
import { namedItems } from '@/lib/yaml'
import { docOf, useDoc, useEditor, useSyntaxError } from '@/store/editor'

type AfterAdd = (source: Source) => string | undefined

/** What is added here is used here, unless it already is. */
const take: AfterAdd = (src) =>
  providersOf(docOf(useEditor.getState().text)).some((p) => p.id === src.id)
    ? undefined
    : takeSource(src)

export function ProxiesPage() {
  const doc = useDoc()
  const syntax = useSyntaxError()
  const library = useQuery(queries.sources)
  const [picking, setPicking] = useState(false)
  const [afterAdd, setAfterAdd] = useState<AfterAdd | null>(null)
  const [source, setSource] = useState<SourceFilter>(ALL)
  const [query, setQuery] = useState('')
  const allRef = useRef<HTMLDivElement>(null)

  const hasSources = useMemo(() => providersOf(doc).length > 0, [doc])
  const hasNodes = hasSources || namedItems(doc, 'proxies').length > 0
  const empty = library.data?.length === 0 && !hasNodes

  const add = (after: AfterAdd = take) => setAfterAdd(() => after)
  const close = () => setAfterAdd(null)
  const show = (from: SourceFilter, name: string) => {
    setSource(from)
    setQuery(name)
    requestAnimationFrame(() =>
      allRef.current?.scrollIntoView({ block: 'start', behavior: 'smooth' }),
    )
  }
  useIntentOf('add-nodes', () => (empty ? add() : setPicking(true)), !library.isPending)
  useIntentOf('proxy-provider', ({ name }) => reveal(shownAs('data-provider', name)))
  useIntentOf('proxy', ({ name }) => show(ALL, name))

  return (
    <div className="mx-auto grid max-w-4xl grid-cols-1 gap-7 px-4 py-6 md:px-6">
      <SyntaxBanner />
      {!syntax && <AdoptBanner scope="nodes" />}

      {empty && !picking ? (
        <Card className="shadow-none">
          <Empty
            icon={<ServerIcon />}
            title="暂无节点"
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
            onShowNodes={(name) => show(providerSource(name), '')}
          />
          {hasNodes && (
            <div ref={allRef} className="scroll-mt-4">
              <AllNodes source={source} onSource={setSource} query={query} onQuery={setQuery} />
            </div>
          )}
        </>
      )}

      <Dialog open={afterAdd !== null} onOpenChange={(open) => !open && close()}>
        {afterAdd && <SourceSheet useAfter source={null} onDone={close} onSaved={afterAdd} />}
      </Dialog>
    </div>
  )
}
