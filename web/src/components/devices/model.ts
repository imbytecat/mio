// What is known of a device, and how it takes its config in.
import {
  LaptopIcon,
  MonitorSmartphoneIcon,
  RouterIcon,
  SmartphoneIcon,
  TabletIcon,
  type LucideIcon,
} from 'lucide-react'

import { configURL } from '@/lib/api'
import { DATABASES } from '@/lib/geo'
import { queries, queryClient } from '@/lib/query'
import type { Device, Target, Visit } from '@/lib/types'

/**
 * Has the lists of devices loaded again after one was changed. Until that is done, they have it the
 * way the server just answered.
 */
export function devicesChanged(saved?: Device) {
  if (saved) {
    queryClient.setQueriesData<Device[]>({ queryKey: ['devices'] }, (list) =>
      list?.flatMap((d) => {
        if (d.id !== saved.id) return d
        return d.profileId === saved.profileId ? saved : []
      }),
    )
    queryClient.setQueryData(queries.devices(saved.profileId).queryKey, (list) =>
      list?.every((d) => d.id !== saved.id) ? [...list, saved] : list,
    )
  }
  void queryClient.invalidateQueries({ queryKey: ['devices'] })
  void queryClient.invalidateQueries(queries.profiles)
}

/** Whether the address Mio is open at leads other devices nowhere. */
export const isLoopback = (hostname = location.hostname): boolean =>
  hostname === 'localhost' || hostname === '[::1]' || hostname.startsWith('127.')

/** One of the ways a target has to get an address into its clients, filled in. */
export const fillIn = (template: string, address: string, name: string): string =>
  template
    .replaceAll('{address}', address)
    .replaceAll('{url}', encodeURIComponent(address))
    .replaceAll('{name}', encodeURIComponent(name))

/** What gets the config of a device into its client. An empty one is no way its client has. */
export interface Ways {
  address: string
  link: string
  code: string
  command: string
}

export function waysInto(device: Device, target: Target | undefined, profile: string): Ways {
  const address = configURL(device.token)
  const fill = (template = '') => fillIn(template, address, profile)
  return {
    address,
    link: fill(target?.link),
    code: fill(target?.code),
    command: fill(target?.command),
  }
}

/** Hides the token of a device in a text that others may see on the screen. */
export const masked = (text: string, { token }: Device): string =>
  text.replaceAll(token, `${token.slice(0, 6)}…`)

export function iconOf({ lastVisit }: Device, target: Target | undefined): LucideIcon {
  // What takes its config in by a command has no screen.
  if (target?.command) return RouterIcon
  switch (lastVisit?.client.type) {
    case 'mobile':
      return SmartphoneIcon
    case 'tablet':
      return TabletIcon
    case 'desktop':
      return LaptopIcon
    default:
      return MonitorSmartphoneIcon
  }
}

export interface DeviceState {
  tone: 'quiet' | 'warning' | 'error'
  text: string
}

/** Where a device is with its config, by the last time it asked for it. */
export function stateOf(
  { target, lastVisit }: Pick<Device, 'target' | 'lastVisit'>,
  published: number | null,
): DeviceState {
  if (!lastVisit) return { tone: 'quiet', text: '还没有获取过配置' }
  if (lastVisit.error) return { tone: 'error', text: `获取失败：${lastVisit.error}` }
  if (lastVisit.name !== target) return { tone: 'warning', text: '更换客户端后还没有获取过配置' }
  return lastVisit.version === published
    ? { tone: 'quiet', text: '已是最新' }
    : { tone: 'warning', text: `还在使用第 ${lastVisit.version} 版` }
}

/** What a device asked for: its config, a Geo database, or one category of it. */
export function askedFor({ kind, name, version }: Visit, targets: Target[]): string {
  if (kind === 'config') {
    const client = targets.find((t) => t.id === name)?.name ?? name
    return `${client} 配置${version ? ` · 第 ${version} 版` : ''}`
  }
  const [, set, code] = /^(geosite|geoip)-(.+)\.srs$/.exec(name) ?? []
  if (code) return `${set === 'geoip' ? 'GeoIP' : 'GeoSite'} 分类 ${code}`
  return `${DATABASES[name]?.label ?? name} 数据库`
}
