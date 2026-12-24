import { describe, expect, it } from 'vitest'

import type { Link, Target, Visit } from '@/lib/types'
import { parseDoc } from '@/lib/yaml'

import { askedFor, fetchCommand, formatsInUse, installURL } from './targets'

const target = (id: string, name: string, install = ''): Target => ({
  id,
  name,
  install,
  extension: '',
  requires: '',
  settings: [],
  groupSettings: [],
})
const mihomo = target('mihomo', 'Mihomo', 'clash://install-config?url={url}&name={name}')
const singbox = target('sing-box', 'sing-box')
const dae = target('dae', 'dae')
const targets = [mihomo, singbox, dae]

const visit = (kind: Visit['kind'], name: string, version = 0) => ({ kind, name, version }) as Visit

describe('formatsInUse', () => {
  const ids = (text: string, ...visits: Visit[]) =>
    formatsInUse(
      targets,
      parseDoc(text),
      visits.map((lastVisit) => ({ lastVisit }) as Link),
    ).map((t) => t.id)

  it('has the default format, those with settings and those devices ask for', () => {
    expect(ids('mode: rule\n')).toEqual(['mihomo'])
    expect(ids('mode: rule\ndae:\n')).toEqual(['mihomo', 'dae'])
    expect(ids('proxy-groups: [{name: A}, {name: B, sing-box: {default: C}}]\n')).toEqual([
      'mihomo',
      'sing-box',
    ])
    expect(ids('mode: rule\n', visit('config', 'sing-box', 1), visit('geo', 'dae'))).toEqual([
      'mihomo',
      'sing-box',
    ])
  })
})

describe('links', () => {
  const url = 'https://mio.example/sub/abc?format=dae'

  it('open in a client that can take them', () => {
    expect(installURL(mihomo, url, '家里 & 公司')).toBe(
      `clash://install-config?url=${encodeURIComponent(url)}&name=${encodeURIComponent('家里 & 公司')}`,
    )
    expect(installURL(dae, url, '家里')).toBeUndefined()
  })

  it('come with a command for dae, which replaces its config only when there is a new one', () => {
    expect(fetchCommand(mihomo, url)).toBeUndefined()
    expect(fetchCommand(dae, url)).toBe(
      `(umask 077; curl -fsSL '${url}' -o /etc/dae/new.dae && dae validate -c /etc/dae/new.dae && mv /etc/dae/new.dae /etc/dae/config.dae && dae reload)`,
    )
  })
})

describe('askedFor', () => {
  it('names configs and Geo files for people', () => {
    expect(askedFor(visit('config', 'sing-box', 3), targets)).toBe('sing-box 配置 · 第 3 版')
    expect(askedFor(visit('config', 'mihomo'), targets)).toBe('Mihomo 配置')
    expect(askedFor(visit('config', 'gone', 1), targets)).toBe('gone 配置 · 第 1 版')
    expect(askedFor(visit('geo', 'geosite'), targets)).toBe('GeoSite 数据库')
    expect(askedFor(visit('geo', 'geosite-geolocation-!cn.srs'), targets)).toBe(
      'GeoSite 分类 geolocation-!cn',
    )
    expect(askedFor(visit('geo', 'geoip-telegram.srs'), targets)).toBe('GeoIP 分类 telegram')
    expect(askedFor(visit('geo', 'other'), targets)).toBe('other')
  })
})
