// What is known of a device, and how it takes its config in.
import {
  LaptopIcon,
  MonitorSmartphoneIcon,
  SmartphoneIcon,
  TabletIcon,
  type LucideIcon,
} from 'lucide-react'

import type { Tone } from '@/components/ui/misc'
import { copyText } from '@/lib/clipboard'
import { DATABASES } from '@/lib/geo'
import { queries, queryClient } from '@/lib/query'
import type { Device, DeviceSpec, Visit } from '@/lib/types'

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
  // The first device of a profile has it published.
  void queryClient.invalidateQueries({ queryKey: ['profile'] })
}

/** What a new device of a profile starts from, besides those it has. */
export const newDevice = (devices: Device[], profileId: string): DeviceSpec => ({
  name: devices.length === 0 ? '我的设备' : '',
  profileId,
})

/** Whether an address leads other devices nowhere. */
export const isLoopback = (address: string): boolean =>
  /^(localhost|\[::1\]|127\..*)$/.test(new URL(address).hostname)

/** Copies what a client takes the config of a device in by. */
export const copyLink = ({ url }: Device) => copyText(url, '已复制配置链接')

/** What opens a config in the client of the device it is clicked on, by the name of the profile. */
export const importLink = (address: string, profile: string): string =>
  `clash://install-config?url=${encodeURIComponent(address)}&name=${encodeURIComponent(profile)}`

/** The address of a device without most of its token, for others may see the screen. */
export const masked = ({ url }: Device): string => url.replace(/(?<=\/[^/]{6})[^/]+$/, '…')

export function iconOf({ lastVisit }: Device): LucideIcon {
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
  tone: Tone
  text: string
}

/** Where a device is with its config, by the last time it asked for it. */
export function stateOf(
  { lastVisit }: Pick<Device, 'lastVisit'>,
  published: number | null,
): DeviceState {
  if (!lastVisit) return { tone: 'gray', text: '还没有获取过配置' }
  if (lastVisit.error) return { tone: 'red', text: `获取失败：${lastVisit.error}` }
  return lastVisit.version === published
    ? { tone: 'green', text: '已是最新' }
    : { tone: 'amber', text: `还在使用第 ${lastVisit.version} 版` }
}

/** What a device asked for: its config or a Geo database. */
export function askedFor({ kind, name, version }: Visit): string {
  if (kind === 'config') return version ? `配置 · 第 ${version} 版` : '配置'
  return `${DATABASES[name]?.label ?? name} 数据库`
}
