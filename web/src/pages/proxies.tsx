import { useQuery } from '@tanstack/react-query'
import { PlusIcon, ServerIcon } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { toast } from 'sonner'

import { providersOf } from '@/components/library/model'
import { SourceSheet } from '@/components/library/source-sheet'
import {
  ALL,
  AllNodes,
  LOOSE,
  providerSource,
  type SourceFilter,
} from '@/components/proxies/all-nodes'
import { RefineSheet } from '@/components/proxies/refine-sheet'
import { SourceList } from '@/components/proxies/source-list'
import { SourcePicker } from '@/components/proxies/source-picker'
import { assign, takeSources } from '@/components/proxies/use-source'
import { openPublish } from '@/components/publish-dialog'
import { Button } from '@/components/ui/button'
import { DialogFor } from '@/components/ui/dialog'
import { Card, Empty, SectionHeader } from '@/components/ui/misc'
import { Page } from '@/components/ui/page'
import { seqOf } from '@/lib/config'
import { reveal, scrollTo, shownAs, useIntentOf } from '@/lib/intent'
import { queries } from '@/lib/query'
import type { Source } from '@/lib/types'
import { docOf } from '@/lib/yaml/doc'
import { useDoc, useEditor, useLocked } from '@/store/editor'

type Open =
  | { kind: 'pick' }
  /** Adds nodes to the library, for a place that waits for a source or as another one. */
  | { kind: 'add'; for?: string }
  | { kind: 'refine'; provider: string; naming: boolean }
  | { kind: 'edit'; source: Source }

/** Has the profile use a source, unless it does already. */
const take = (src: Source) =>
  providersOf(docOf(useEditor.getState().text)).some((p) => p.id === src.id)
    ? undefined
    : takeSources([src])

export function ProxiesPage() {
  const doc = useDoc()
  const locked = useLocked()
  const library = useQuery(queries.sources)
  const [open, setOpen] = useState<Open | null>(null)
  const [source, setSource] = useState<SourceFilter>(ALL)
  const [query, setQuery] = useState('')
  const allRef = useRef<HTMLDivElement>(null)

  const providers = useMemo(() => providersOf(doc), [doc])
  const hasNodes = providers.length > 0 || Boolean(seqOf(doc, 'proxies')?.items.length)
  const choices = (library.data ?? []).filter((s) => !providers.some((p) => p.id === s.id))

  const close = () => setOpen(null)
  // Without anything to pick, there is only something new to add.
  const add = () => {
    if (!locked) setOpen({ kind: choices.length > 0 ? 'pick' : 'add' })
  }
  const show = (from: SourceFilter, name: string) => {
    setSource(from)
    setQuery(name)
    requestAnimationFrame(() => scrollTo(allRef.current, 'start'))
  }
  useIntentOf('add-nodes', add, !library.isPending)
  useIntentOf('proxy-provider', ({ name }) => reveal(shownAs('data-provider', name)))
  useIntentOf('use-of', ({ id }) => {
    const user = providers.find((p) => p.id === id)
    if (user) reveal(shownAs('data-provider', user.name))
    // Only the version devices get still has it.
    else openPublish()
  })
  useIntentOf('proxy', ({ name, source }) => show(source ? providerSource(source) : LOOSE, name))

  // The source being set up may go or get another name meanwhile.
  const refining = open?.kind === 'refine' ? open.provider : null
  const gone = refining !== null && !providers.some((p) => p.name === refining)
  useEffect(() => {
    if (!gone) return
    toast.error(`“${refining}”已被移除或改名，未保存的设置已放弃`)
    setOpen(null)
  }, [gone, refining])

  const addButton = (
    <Button size="sm" onClick={add} disabled={locked || library.isPending}>
      <PlusIcon />
      添加节点
    </Button>
  )
  return (
    <Page>
      {!hasNodes ? (
        <Card>
          <Empty icon={<ServerIcon />} title="还没有节点" action={addButton} />
        </Card>
      ) : (
        <>
          <section className="grid grid-cols-1 gap-3">
            <SectionHeader title="节点来源" count={providers.length} actions={addButton} />
            {providers.length > 0 && (
              <SourceList
                choices={choices}
                onOpen={(provider, naming = false) => setOpen({ kind: 'refine', provider, naming })}
                onShowNodes={(name) => show(providerSource(name), '')}
                onEditSource={(source) => setOpen({ kind: 'edit', source })}
                onAssignNew={(name) => setOpen({ kind: 'add', for: name })}
              />
            )}
          </section>
          <div ref={allRef} className="scroll-mt-4">
            <AllNodes
              source={source}
              onSource={setSource}
              query={query}
              onQuery={setQuery}
              onEditSource={(provider) => {
                const id = providers.find((p) => p.name === provider)?.id
                const source = library.data?.find((s) => s.id === id)
                if (source) setOpen({ kind: 'edit', source })
              }}
            />
          </div>
        </>
      )}

      <DialogFor value={open} onClose={close}>
        {(open) => {
          switch (open.kind) {
            case 'pick':
              return (
                <SourcePicker
                  choices={choices}
                  onNew={() => setOpen({ kind: 'add' })}
                  onDone={close}
                />
              )
            case 'add':
              return (
                <SourceSheet
                  source={null}
                  onDone={close}
                  onSaved={(saved) => {
                    if (open.for === undefined) return take(saved)
                    assign(open.for, saved)
                    return undefined
                  }}
                />
              )
            case 'refine':
              return (
                <RefineSheet
                  name={open.provider}
                  naming={open.naming}
                  onEditSource={(source) => setOpen({ kind: 'edit', source })}
                  onDone={close}
                />
              )
            case 'edit':
              return <SourceSheet source={open.source} onDone={close} />
          }
        }}
      </DialogFor>
    </Page>
  )
}
