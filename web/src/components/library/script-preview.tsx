// What came of the script of a source: its nodes, what it asked for on the way
// there, and what it wrote.
import { SearchIcon } from 'lucide-react'
import { useMemo, useState } from 'react'

import { CodeEditor } from '@/components/code-editor'
import { Button } from '@/components/ui/button'
import { Select } from '@/components/ui/menu'
import { Mono } from '@/components/ui/misc'
import { NothingToShow } from '@/components/ui/preview'
import { errorMessage } from '@/lib/api'
import type { ScriptRequest } from '@/lib/types'
import { cn } from '@/lib/utils'

import type { Switches } from './node-comparison'
import { NodesPreview } from './preview'
import type { usePreview } from './use-preview'
import { useContent, type Ran, type ScriptState } from './use-script'

/** How much of an address there is room for in a list. */
const LONGEST = 72

/** What a script asked for, in a line. */
function titleOf({ method, url }: ScriptRequest): string {
  const short = url.replace(/^https?:\/\//, '')
  return `${method} ${short.length > LONGEST ? `${short.slice(0, LONGEST)}…` : short}`
}

/** JSON with a line for everything in it, and anything else as it is. */
function legible(text: string): { text: string; language: 'yaml' | 'text' } {
  try {
    return { text: JSON.stringify(JSON.parse(text), null, 2), language: 'yaml' }
  } catch {
    return { text, language: 'text' }
  }
}

function Content({ text: raw, searches }: { text: string; searches: number }) {
  const { text, language } = useMemo(() => legible(raw), [raw])
  return (
    <div className="min-h-0 flex-1 border-t">
      <CodeEditor
        label="响应内容"
        language={language}
        value={text}
        readOnly
        wrap
        searches={searches}
      />
    </div>
  )
}

/** What came for the requests of a script, one of them at a time. */
function Responses({
  ran,
  requests,
  searches,
}: {
  ran: Ran
  requests: ScriptRequest[]
  searches: number
}) {
  // The last one mostly has the nodes.
  const [picked, pick] = useState(Infinity)
  const at = Math.min(picked, requests.length - 1)
  const { content, error } = useContent(ran, at)
  const request = requests[at]
  if (!request)
    return (
      <NothingToShow>
        {!ran.spec ? '运行后显示响应内容' : ran.running ? '正在运行…' : '脚本未发送请求'}
      </NothingToShow>
    )
  const { method, url, status } = request
  const wrong = request.error || (error && errorMessage(error))
  return (
    <>
      <div className="flex shrink-0 items-center gap-3 border-t px-3 py-2 text-xs">
        {requests.length > 1 ? (
          <Select
            size="sm"
            aria-label="请求"
            className="min-w-0 flex-1 font-mono text-xs"
            value={String(at)}
            onChange={(at) => pick(Number(at))}
            options={requests.map((request, i) => ({
              value: String(i),
              label: titleOf(request),
              hint: request.status ? `HTTP ${request.status}` : request.error,
            }))}
          />
        ) : (
          <Mono className="min-w-0 flex-1 truncate text-xs" title={url}>
            {method} {url}
          </Mono>
        )}
        <span
          className={cn(
            'shrink-0 tabular-nums',
            status < 200 || status >= 300 ? 'text-warning' : 'text-muted-foreground',
          )}
        >
          {status || '无响应'}
        </span>
      </div>
      {content?.cut && (
        <p className="shrink-0 border-t px-3 py-2 text-xs text-muted-foreground">
          内容较长，仅显示前 1 MB，脚本将获取全部内容。
        </p>
      )}
      {content?.text ? (
        <Content text={content.text} searches={searches} />
      ) : (
        <div className="flex-1 border-t">
          <NothingToShow>{wrong || (content ? '响应内容为空' : '正在读取…')}</NothingToShow>
        </div>
      )}
    </>
  )
}

const Console = ({ text }: { text: string }) => (
  <div className="flex max-h-[40%] shrink-0 flex-col border-t bg-muted/25">
    <h4 className="px-3 pt-2.5 text-xs font-medium">控制台输出</h4>
    <pre
      tabIndex={0}
      className="min-h-0 overflow-auto rounded-sm px-3 pt-1.5 pb-3 font-mono text-xs leading-relaxed wrap-anywhere whitespace-pre-wrap text-muted-foreground outline-none focus-visible:ring-2 focus-visible:ring-ring/40 focus-visible:ring-inset"
    >
      {text}
    </pre>
  </div>
)

export function ScriptPreview({
  state: { did: run, outdated, example, ran },
  preview,
  switches,
}: {
  state: ScriptState
  preview: ReturnType<typeof usePreview>
  switches: Switches
}) {
  const { nodes } = preview
  const requests = run?.requests ?? []
  /** The script is to be changed, not where it gets to. */
  const flawed = Boolean(run?.error) && !run?.temporary

  // Until there are nodes for the first time, a script is written with a look at what came.
  const [found, setFound] = useState(nodes.length > 0)
  const [lacking, setLacking] = useState(false)
  const [chosen, choose] = useState<'nodes' | 'responses' | null>(null)
  const [searches, setSearches] = useState(0)
  if (!found && nodes.length > 0) {
    setFound(true)
    choose(null)
  }
  // While it runs again, everything stays in its place.
  const lacks = run && !ran.running ? !found && flawed && requests.length > 0 : lacking
  if (lacks !== lacking) setLacking(lacks)

  return (
    <NodesPreview
      spec={ran.spec}
      preview={{ ...preview, busy: preview.busy || ran.running }}
      switches={switches}
      doing="正在运行…"
      issue={!flawed || outdated ? undefined : example ? null : '脚本有误'}
      note={ran.spec && outdated && '以下是修改前的运行结果。'}
      none={
        !ran.spec
          ? '运行后显示节点'
          : flawed && example
            ? '示例未提取到节点，请根据响应内容修改'
            : undefined
      }
      other={{
        title: '响应内容',
        shown: (chosen ?? (lacks ? 'responses' : 'nodes')) === 'responses',
        onShow: (shown) => choose(shown ? 'responses' : 'nodes'),
        aside: requests.length > 0 && (
          <Button
            size="xs"
            variant="ghost"
            className="-mr-1 text-muted-foreground"
            onClick={() => setSearches(searches + 1)}
          >
            <SearchIcon />
            查找
          </Button>
        ),
        body: <Responses ran={ran} requests={requests} searches={searches} />,
      }}
      below={run?.console && <Console text={run.console} />}
    />
  )
}
