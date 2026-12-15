import { AlertCircleIcon, ClipboardPasteIcon, PlusIcon, RssIcon } from 'lucide-react'
import { useRef, useState } from 'react'
import { Link } from 'wouter'

import { ALL, AllNodes, providerSource, type SourceFilter } from '@/components/proxies/all-nodes'
import { reveal } from '@/components/proxies/helpers'
import { ImportSheet, ManualProxies, NodeSheet } from '@/components/proxies/manual'
import { Providers, ProviderSheet } from '@/components/proxies/providers'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { Card, Empty } from '@/components/ui/misc'
import { useIntentOf } from '@/lib/intent'
import { keyedItems, namedItems } from '@/lib/yaml'
import { useDoc, useSyntaxError } from '@/store/editor'

type Sheet =
  | { kind: 'provider'; name: string | null; url?: string }
  | { kind: 'node'; name: string | null }
  | { kind: 'import' }

const selector = (attr: string, name: string) => `[${attr}="${globalThis.CSS.escape(name)}"]`

export function ProxiesPage() {
  const doc = useDoc()
  const syntax = useSyntaxError()
  const [sheet, setSheet] = useState<Sheet | null>(null)
  const [source, setSource] = useState<SourceFilter>(ALL)
  const [query, setQuery] = useState('')
  const allRef = useRef<HTMLDivElement>(null)

  const providers = keyedItems(doc, 'proxy-providers').length
  const manual = namedItems(doc, 'proxies').length
  const empty = providers === 0 && manual === 0

  const addSubscription = () => setSheet({ kind: 'provider', name: null })
  const importNodes = () => setSheet({ kind: 'import' })
  const showAll = () =>
    requestAnimationFrame(() =>
      allRef.current?.scrollIntoView({ block: 'start', behavior: 'smooth' }),
    )

  useIntentOf('add-subscription', addSubscription)
  useIntentOf('proxy-provider', (i) => reveal(selector('data-provider', i.name)))
  useIntentOf('proxy', (i) => {
    const target = selector('data-proxy', i.name)
    if (document.querySelector(target)) {
      reveal(target)
      return
    }
    // A node from a subscription: find it in the full list.
    setSource(ALL)
    setQuery(i.name)
    showAll()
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
            icon={<RssIcon />}
            title="先添加一个订阅"
            action={
              <div className="flex flex-wrap justify-center gap-2">
                <Button size="sm" onClick={addSubscription}>
                  <PlusIcon />
                  添加订阅
                </Button>
                <Button size="sm" variant="outline" onClick={importNodes}>
                  <ClipboardPasteIcon />
                  导入节点
                </Button>
              </div>
            }
          >
            粘贴机场给的订阅链接，节点会自动下载、加入策略组，并跟着机场更新。只有几条
            vmess://、ss:// 之类的分享链接时，用「导入节点」。
          </Empty>
        </Card>
      ) : (
        <>
          <Providers
            onAdd={addSubscription}
            onEdit={(name) => setSheet({ kind: 'provider', name })}
            onShowNodes={(name) => {
              setSource(providerSource(name))
              setQuery('')
              showAll()
            }}
          />
          <ManualProxies
            onAdd={() => setSheet({ kind: 'node', name: null })}
            onImport={importNodes}
            onEdit={(name) => setSheet({ kind: 'node', name })}
          />
          <div ref={allRef} className="scroll-mt-4">
            <AllNodes
              source={source}
              onSource={setSource}
              query={query}
              onQuery={setQuery}
              onEdit={(name) => setSheet({ kind: 'node', name })}
            />
          </div>
        </>
      )}

      <Dialog open={sheet !== null} onOpenChange={(open) => !open && close()}>
        {sheet?.kind === 'provider' && (
          <ProviderSheet
            key={`provider:${sheet.name ?? '+'}:${sheet.url ?? ''}`}
            name={sheet.name}
            url={sheet.url}
            onDone={close}
          />
        )}
        {sheet?.kind === 'node' && (
          <NodeSheet key={`node:${sheet.name ?? '+'}`} name={sheet.name} onDone={close} />
        )}
        {sheet?.kind === 'import' && (
          <ImportSheet
            onDone={close}
            onSubscribe={(url) => setSheet({ kind: 'provider', name: null, url })}
          />
        )}
      </Dialog>
    </div>
  )
}
