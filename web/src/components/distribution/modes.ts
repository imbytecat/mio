import type { LinkMode } from '@/lib/types'

/** How a link hands out subscriptions and rule sets (internal/mihomo/render.go). */
export const MODES: Record<LinkMode, { label: string; hint: string; detail: string }> = {
  mirror: {
    label: '经 Mio 中转',
    hint: '推荐',
    detail:
      '订阅和规则集合改由 Mio 转发，设备看不到原始订阅地址和里面的凭据；上游暂时打不开时，设备拿到的是 Mio 缓存的内容。设备更新时需要能访问到 Mio。',
  },
  inline: {
    label: '内嵌成一个文件',
    hint: '单文件',
    detail:
      '把订阅里的节点和规则集合内容直接写进配置，设备只下载这一个文件，随配置一起更新。Mio 还没下载到的部分会改为经 Mio 中转。',
  },
  direct: {
    label: '原样下发',
    hint: '不中转',
    detail:
      '按发布的配置原样下发，订阅和规则集合由设备直接从原地址下载，设备能看到订阅地址。适合 Mio 只在家里能访问、设备在外面也要更新订阅的情况。',
  },
}

export const MODE_ORDER: LinkMode[] = ['mirror', 'inline', 'direct']
