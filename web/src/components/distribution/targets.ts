import { Code } from '@connectrpc/connect'
import { queryOptions, useQuery } from '@tanstack/react-query'

import { api, isCode } from '@/lib/api'
import type { Link, Target, Visit } from '@/lib/types'
import { namedItems, section, type Doc } from '@/lib/yaml'

/** The formats links give, the default first; they do not change while the panel runs. */
export function useTargets() {
  return useQuery({ queryKey: ['targets'], queryFn: api.targets, staleTime: Infinity })
}

/** The file devices get for a config in one format, and what is different in it. */
export const outputOf = (format: string | undefined, text: string, enabled = true) =>
  queryOptions({
    queryKey: ['compiled', format, text],
    queryFn: ({ signal }) => api.compile(text, format!, signal),
    enabled: enabled && format !== undefined,
    // These are large, and out of date with the next edit.
    gcTime: 0,
    // Some formats need a database that may still be downloading.
    retry: (failed, err) => failed < 5 && isCode(err, Code.Unavailable),
  })

/** The formats a config is for: the default one, those it has settings for, and those devices ask for. */
export function formatsInUse(targets: Target[], doc: Doc, links: Link[]): Target[] {
  const asked = links.flatMap(({ lastVisit: v }) => (v?.kind === 'config' ? [v.name] : []))
  const groups = namedItems(doc, 'proxy-groups')
  const mentions = (id: string) =>
    section(doc, id) !== null || groups.some((g) => g.node.get(id, true) !== undefined)
  return targets.filter((t, i) => i === 0 || mentions(t.id) || asked.includes(t.id))
}

/** Opens a link in a client installed on the computer, when the format's clients have such a link. */
export function installURL(target: Target, url: string, name: string): string | undefined {
  if (!target.install) return undefined
  return target.install
    .replaceAll('{url}', encodeURIComponent(url))
    .replaceAll('{name}', encodeURIComponent(name))
}

/** Fetches a config where the client reads it and loads it, for a client that takes in no links. */
export function fetchCommand(target: Target, url: string): string | undefined {
  // dae refuses a config that others can read.
  return target.id === 'dae'
    ? `(umask 077; curl -fsSL '${url}' -o /etc/dae/new.dae && dae validate -c /etc/dae/new.dae && mv /etc/dae/new.dae /etc/dae/config.dae && dae reload)`
    : undefined
}

const DATABASES: Record<string, string> = {
  geoip: 'GeoIP 数据库',
  geosite: 'GeoSite 数据库',
  mmdb: 'GeoIP 数据库（MMDB）',
  asn: 'ASN 数据库',
}

/** What a device asked a link for: a config, a Geo database, or one category of it. */
export function askedFor({ kind, name, version }: Visit, targets: Target[]): string {
  if (kind === 'config') {
    const format = targets.find((t) => t.id === name)?.name ?? name
    return `${format} 配置${version ? ` · 第 ${version} 版` : ''}`
  }
  const [, set, code] = /^(geosite|geoip)-(.+)\.srs$/.exec(name) ?? []
  if (code) return `${set === 'geoip' ? 'GeoIP' : 'GeoSite'} 分类 ${code}`
  return DATABASES[name] ?? name
}
