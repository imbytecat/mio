import {
  AlertCircleIcon,
  ClipboardPasteIcon,
  PencilLineIcon,
  PlusIcon,
  ServerIcon,
} from 'lucide-react'
import { useRef, useState } from 'react'
import { Link } from 'wouter'

import { ALL, AllNodes, providerSource, type SourceFilter } from '@/components/proxies/all-nodes'
import { reveal } from '@/components/proxies/helpers'
import { Sources } from '@/components/proxies/providers'
import type { Kind } from '@/components/proxies/source'
import { SourceSheet, type Start } from '@/components/proxies/source-sheet'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { Card, Empty } from '@/components/ui/misc'
import { useIntentOf } from '@/lib/intent'
import { keyedItems, namedItems } from '@/lib/yaml'
import { useDoc, useSyntaxError } from '@/store/editor'

interface Sheet {
  kind: Kind
  name: string | null
  url?: string
  start?: Start
}

const selector = (attr: string, name: string) => `[${attr}="${globalThis.CSS.escape(name)}"]`

export function ProxiesPage() {
  const doc = useDoc()
  const syntax = useSyntaxError()
  const [sheet, setSheet] = useState<Sheet | null>(null)
  const [source, setSource] = useState<SourceFilter>(ALL)
  const [query, setQuery] = useState('')
  const allRef = useRef<HTMLDivElement>(null)

  const empty =
    keyedItems(doc, 'proxy-providers').length === 0 && namedItems(doc, 'proxies').length === 0

  const addSubscription = (url?: string) =>
    setSheet({ kind: 'http', name: null, ...(url ? { url } : {}) })
  const addSet = (start?: Start) =>
    setSheet({ kind: 'inline', name: null, ...(start ? { start } : {}) })
  const edit = (kind: Kind) => (name: string, start?: Start) =>
    setSheet({ kind, name, ...(start ? { start } : {}) })
  const showNodes = (name: string) => {
    setSource(providerSource(name))
    setQuery('')
    requestAnimationFrame(() =>
      allRef.current?.scrollIntoView({ block: 'start', behavior: 'smooth' }),
    )
  }

  useIntentOf('add-subscription', () => addSubscription())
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
                <Button size="sm" onClick={() => addSubscription()}>
                  <PlusIcon />
                  添加订阅
                </Button>
                <Button size="sm" variant="outline" onClick={() => addSet('paste')}>
                  <ClipboardPasteIcon />
                  粘贴分享链接
                </Button>
                <Button size="sm" variant="outline" onClick={() => addSet('write')}>
                  <PencilLineIcon />
                  手动填写
                </Button>
              </div>
            }
          >
            有机场的订阅链接就添加订阅，节点会跟着机场自动更新。自建的服务器或单独买的线路，粘贴
            vmess://、ss:// 之类的分享链接，或者手动填写。
          </Empty>
        </Card>
      ) : (
        <>
          <Sources
            kind="http"
            onAdd={() => addSubscription()}
            onEdit={edit('http')}
            onShowNodes={showNodes}
          />
          <Sources kind="inline" onAdd={addSet} onEdit={edit('inline')} onShowNodes={showNodes} />
          <div ref={allRef} className="scroll-mt-4">
            <AllNodes
              source={source}
              onSource={setSource}
              query={query}
              onQuery={setQuery}
              onEditSet={(name) => setSheet({ kind: 'inline', name })}
            />
          </div>
        </>
      )}

      <Dialog open={sheet !== null} onOpenChange={(open) => !open && close()}>
        {sheet && (
          <SourceSheet
            key={`${sheet.kind}:${sheet.name ?? '+'}:${sheet.url ?? ''}:${sheet.start ?? ''}`}
            kind={sheet.kind}
            name={sheet.name}
            url={sheet.url}
            start={sheet.start}
            onDone={close}
            onSubscribe={(url) => addSubscription(url)}
          />
        )}
      </Dialog>
    </div>
  )
}
