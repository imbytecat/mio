import { useMutation, useQuery } from '@tanstack/react-query'
import { DatabaseIcon, DownloadIcon, PencilIcon, RefreshCwIcon } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'

import { libraryChanged } from '@/components/library/use-library'
import { Awaiting } from '@/components/ui/awaiting'
import { Button } from '@/components/ui/button'
import {
  Cancel,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogFor,
  DialogHeader,
  DialogTitle,
  useHold,
} from '@/components/ui/dialog'
import { Field, useRefusal } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Facts, Item, Items } from '@/components/ui/item'
import { Tooltip } from '@/components/ui/menu'
import { Badge } from '@/components/ui/misc'
import { api, errorMessage, mayPass } from '@/lib/api'
import { complain } from '@/lib/complain'
import { DATABASES } from '@/lib/geo'
import { cacheOf, isHTTP, OUTDATED, type Cache } from '@/lib/library'
import { queryClient } from '@/lib/query'
import type { GeoDatabase } from '@/lib/types'
import { formatBytes, timeAgo } from '@/lib/utils'

import { parseURL } from './model'
import { Origin } from './origin'

const geoKey = ['geo'] as const

const labelOf = ({ name }: GeoDatabase) => DATABASES[name]?.label ?? name

/** Puts what the server says of one database in the list. */
function show(db: GeoDatabase) {
  queryClient.setQueryData<GeoDatabase[]>(geoKey, (list) =>
    list?.map((d) => (d.name === db.name ? db : d)),
  )
  libraryChanged('geo')
}

/**
 * How a database is after a request about it failed on its way back. Mio goes
 * on without: a slow mirror can take longer than a reverse proxy waits.
 */
async function sinceThen({ name }: GeoDatabase, err: unknown): Promise<GeoDatabase | undefined> {
  if (!mayPass(err)) return undefined
  const list = await queryClient
    .fetchQuery({ queryKey: geoKey, queryFn: api.geo, staleTime: 0 })
    .catch(() => [] as GeoDatabase[])
  return list.find((d) => d.name === name)
}

const hostOf = (url: string) => parseURL(url)?.host ?? url

/** How the copy of a database is. Nobody may have asked for it yet. */
function cacheOfDatabase({ url, fetched, error }: GeoDatabase, busy: boolean): Cache | undefined {
  if (!fetched && !error && !busy) return { tone: 'gray', label: '还没有下载' }
  return cacheOf({ url, state: { status: !fetched ? 'error' : error ? 'stale' : 'ok' } }, busy)
}

function Status({ db, busy }: { db: GeoDatabase; busy: boolean }) {
  if (busy) {
    if (!db.nextUrl || db.nextError) return <>正在下载…</>
    return <>正在从 {hostOf(db.nextUrl)} 下载，完成后改用这个地址…</>
  }
  const copy = db.fetched
    ? [
        formatBytes(db.size),
        `${timeAgo(db.fetched)}更新`,
        db.error && (
          <span className="text-warning">
            {OUTDATED}：{db.error}
          </span>
        ),
      ]
    : [
        db.error ? (
          <span className="text-destructive">下载失败：{db.error}</span>
        ) : (
          '首次使用时自动下载'
        ),
      ]
  return (
    <Facts
      of={[
        ...copy,
        <Origin url={db.url} />,
        db.nextError && (
          <span className="text-warning">
            未能改用 {hostOf(db.nextUrl)}：{db.nextError}
          </span>
        ),
      ]}
    />
  )
}

function Row({ db, onEdit }: { db: GeoDatabase; onEdit: () => void }) {
  const refresh = useMutation({
    mutationFn: () => api.refreshGeo(db.name),
    onSuccess: (updated) => {
      show(updated)
      toast.success(`已更新 ${labelOf(updated)}`)
    },
    onError: async (err) => {
      if ((await sinceThen(db, err))?.refreshing) return
      complain(err)
      void queryClient.invalidateQueries({ queryKey: geoKey })
    },
  })
  const busy = refresh.isPending || db.refreshing
  const label = db.fetched ? '立即更新' : '立即下载'
  return (
    <Item
      icon={DatabaseIcon}
      dot={cacheOfDatabase(db, busy)}
      name={labelOf(db)}
      marks={db.url !== db.defaultUrl && <Badge variant="outline">自定义地址</Badge>}
      note={DATABASES[db.name]?.purpose}
      detail={<Status db={db} busy={busy} />}
      actions={
        <>
          <Tooltip content={label}>
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label={`${label} ${labelOf(db)}`}
              disabled={busy}
              onClick={() => refresh.mutate()}
            >
              {db.fetched || busy ? (
                <RefreshCwIcon className={busy ? 'animate-spin' : ''} />
              ) : (
                <DownloadIcon />
              )}
            </Button>
          </Tooltip>
          <Tooltip content="修改地址">
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label={`修改 ${labelOf(db)} 的地址`}
              onClick={onEdit}
            >
              <PencilIcon />
            </Button>
          </Tooltip>
        </>
      }
    />
  )
}

/** Asks where a database comes from. An address is taken once a download from it worked. */
function AddressDialog({ db, onClose }: { db: GeoDatabase; onClose: () => void }) {
  /** As it is typed: nothing stands for the default. */
  const written = (address: string) => (address === db.defaultUrl ? '' : address)
  const current = written(db.url)
  // One that is still on its way or did not work is there to be corrected.
  const [url, setURL] = useState(written(db.nextUrl || db.url))
  const [typed, setTyped] = useState(false)
  const wanted = written(url.trim())
  const done = (now: GeoDatabase, to: string) => {
    toast.success(
      to === current ? `${labelOf(now)} 仍使用原来的地址` : `已从新地址下载 ${labelOf(now)}`,
    )
    onClose()
  }
  const save = useMutation({
    mutationFn: (to: string) => api.updateGeo(db.name, to),
    onSuccess: (updated, to) => {
      show(updated)
      done(updated, to)
    },
    onError: async (err, to) => {
      const now = await sinceThen(db, err)
      if (now?.refreshing) {
        toast.info(`仍在下载 ${labelOf(now)}，完成后自动改用新地址`)
        onClose()
      } else if (now && !now.nextUrl && written(now.url) === to) done(now, to)
    },
  })
  useHold(save.isPending)
  const { around } = useRefusal<HTMLFormElement>(save.error)
  const issue = save.error ? errorMessage(save.error) : !typed && db.nextError
  return (
    <DialogContent className="max-w-md">
      <DialogHeader>
        <DialogTitle>{labelOf(db)} 的下载地址</DialogTitle>
        <DialogDescription>所有配置共用，下载成功后才会替换现有的数据库。</DialogDescription>
      </DialogHeader>
      <form
        ref={around}
        className="grid gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate(wanted)
        }}
      >
        <Field
          label="地址"
          error={wanted && !isHTTP(wanted) ? '请填写 http:// 或 https:// 开头的地址' : issue}
          hint="留空时使用默认地址"
        >
          <Input
            autoFocus
            value={url}
            onChange={(e) => {
              setURL(e.target.value)
              setTyped(true)
              save.reset()
            }}
            placeholder={db.defaultUrl}
            autoComplete="off"
          />
        </Field>
        <DialogFooter>
          <Cancel />
          {db.nextUrl && (
            <Button
              variant="outline"
              onClick={() => save.mutate(current)}
              disabled={save.isPending}
            >
              保留原来的地址
            </Button>
          )}
          <Button
            type="submit"
            pending={save.isPending}
            disabled={(wanted !== '' && !isHTTP(wanted)) || wanted === current}
          >
            {save.isPending ? '正在下载…' : '下载并使用'}
          </Button>
        </DialogFooter>
      </form>
    </DialogContent>
  )
}

/** The Geo databases, which Mio downloads for rules, and passes on to devices. */
export function GeoDatabases() {
  const [editing, setEditing] = useState<string | null>(null)
  const geo = useQuery({
    queryKey: geoKey,
    queryFn: api.geo,
    refetchInterval: (q) => (q.state.data?.some((d) => d.refreshing) ? 1500 : false),
  })
  if (!geo.data) return <Awaiting of={geo} className="py-16" />
  return (
    <section className="grid gap-3">
      <p className="text-[13px] text-muted-foreground">Mio 每天更新，设备从 Mio 下载。</p>
      <Items>
        {Object.keys(DATABASES).map((name) => {
          const db = geo.data.find((db) => db.name === name)
          return db && <Row key={name} db={db} onEdit={() => setEditing(name)} />
        })}
      </Items>
      <DialogFor value={editing} onClose={() => setEditing(null)}>
        {(name) => {
          const db = geo.data.find((db) => db.name === name)
          return db && <AddressDialog db={db} onClose={() => setEditing(null)} />
        }}
      </DialogFor>
    </section>
  )
}
