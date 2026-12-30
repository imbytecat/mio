// What is known of a device or a share, and how it takes in what it gets.
import {
  LaptopIcon,
  MonitorSmartphoneIcon,
  Share2Icon,
  SmartphoneIcon,
  TabletIcon,
  type LucideIcon,
} from 'lucide-react'

import type { Tone } from '@/components/ui/misc'
import { copyText } from '@/lib/clipboard'
import { DATABASES } from '@/lib/geo'
import { SHARED_AS } from '@/lib/library'
import { queries, queryClient } from '@/lib/query'
import type { Device, DeviceSpec, Visit } from '@/lib/types'

/** Whether it is a share, which gets the nodes of some sources instead of the config of a profile. */
export const isShare = ({ profileId }: Pick<Device, 'profileId'>): boolean => profileId === ''

/** What is said of one, which the server takes as a whole when a part of it changes. */
export const specOf = ({ name, profileId, sources, disabled }: Device): DeviceSpec => ({
  name,
  profileId,
  sources,
  disabled,
})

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
  // They say which shares have them.
  void queryClient.invalidateQueries(queries.sources)
  void queryClient.invalidateQueries(queries.profiles)
  // The first device of a profile has it published.
  void queryClient.invalidateQueries({ queryKey: ['profile'] })
}

/** What a new device of a profile starts from, besides those it has. */
export const newDevice = (devices: Device[], profileId: string): DeviceSpec => ({
  name: devices.length === 0 ? '我的设备' : '',
  profileId,
  sources: [],
  disabled: false,
})

/** What a new share starts from, with all nodes of some sources. */
export const newShare = (sources: string[]): DeviceSpec => ({
  name: '',
  profileId: '',
  sources: sources.map((id) => ({ id, without: [] })),
  disabled: false,
})

/** Whether an address leads other devices nowhere. */
export const isLoopback = (address: string): boolean =>
  /^(localhost|\[::1\]|127\..*)$/.test(new URL(address).hostname)

/** Whether an address is only one for those in the same network, as far as it says so. */
export function isLocal(address: string): boolean {
  const { hostname } = new URL(address)
  return (
    /^(10|192\.168|169\.254|172\.(1[6-9]|2\d|3[01])|100\.(6[4-9]|[7-9]\d|1[01]\d|12[0-7]))\.[\d.]+$/.test(
      hostname,
    ) ||
    /^\[f[cde]/.test(hostname) ||
    /^[^.:]+$|\.(local|lan|internal|home\.arpa)$/.test(hostname)
  )
}

/** What a client takes in to get something from Mio. */
export const linkName = (device: Pick<Device, 'profileId'>): string =>
  isShare(device) ? '订阅链接' : '配置链接'

export const copyLink = (device: Device) => copyText(device.url, `已复制${linkName(device)}`)

/** What opens a config in the client of the device it is clicked on, by the name of the profile. */
export const importLink = (address: string, profile: string): string =>
  `clash://install-config?url=${encodeURIComponent(address)}&name=${encodeURIComponent(profile)}`

/** The address of a device without most of its token, for others may see the screen. */
export const masked = ({ url }: Device): string => url.replace(/(?<=\/[^/]{6})[^/]+$/, '…')

export function iconOf(device: Device): LucideIcon {
  switch (device.lastVisit?.client.type) {
    case 'mobile':
      return SmartphoneIcon
    case 'tablet':
      return TabletIcon
    case 'desktop':
      return LaptopIcon
    default:
      return isShare(device) ? Share2Icon : MonitorSmartphoneIcon
  }
}

export interface DeviceState {
  tone: Tone
  text: string
}

/** Where a device is with what it gets, by the last time it asked for that. */
export function stateOf(
  { profileId, lastVisit }: Pick<Device, 'profileId' | 'lastVisit'>,
  published: number | null,
): DeviceState {
  const share = isShare({ profileId })
  if (!lastVisit) return { tone: 'gray', text: share ? '尚未获取节点' : '尚未获取配置' }
  if (lastVisit.error) return { tone: 'red', text: `获取失败：${lastVisit.error}` }
  // Its nodes are as they were then.
  if (share) return { tone: 'green', text: '已获取节点' }
  return lastVisit.version === published
    ? { tone: 'green', text: '已是最新' }
    : { tone: 'amber', text: `仍在使用第 ${lastVisit.version} 版` }
}

/** What a device asked for: its config, nodes or a Geo database. */
export function askedFor({ kind, name, version }: Visit): string {
  if (kind === 'config') return version ? `配置 · 第 ${version} 版` : '配置'
  if (kind === 'nodes') return SHARED_AS[name] ?? '节点'
  return `${DATABASES[name]?.label ?? name} 数据库`
}
