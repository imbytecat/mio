import { describe, expect, it } from 'vitest'

import { queries, queryClient } from '@/lib/query'
import type { Device, Target, Visit } from '@/lib/types'

import { askedFor, devicesChanged, fillIn, isLoopback, masked, stateOf } from './model'

const visit = (about: Partial<Visit>) =>
  ({ kind: 'config', name: 'mihomo', version: 3, client: { type: 'mobile' }, ...about }) as Visit

describe('stateOf', () => {
  const state = (lastVisit?: Visit) =>
    stateOf({ target: 'mihomo', ...(lastVisit && { lastVisit }) }, 3)

  it('compares what a device got last with what is published', () => {
    expect(state()).toEqual({ tone: 'quiet', text: '还没有获取过配置' })
    expect(state(visit({}))).toEqual({ tone: 'quiet', text: '已是最新' })
    expect(state(visit({ version: 2 }))).toEqual({ tone: 'warning', text: '还在使用第 2 版' })
  })

  it('tells of a refusal, and of a client that was replaced since', () => {
    expect(state(visit({ version: 0, error: '配置尚未发布' }))).toEqual({
      tone: 'error',
      text: '获取失败：配置尚未发布',
    })
    expect(state(visit({ name: 'sing-box' })).text).toBe('更换客户端后还没有获取过配置')
  })
})

describe('the ways into a client', () => {
  const address = 'https://mio.example/sub/abc123def'

  it('have the address as it is or as a part of a link', () => {
    expect(fillIn('{address}', address, '家里')).toBe(address)
    expect(fillIn('clash://install-config?url={url}&name={name}', address, '家里 & 公司')).toBe(
      `clash://install-config?url=${encodeURIComponent(address)}&name=${encodeURIComponent('家里 & 公司')}`,
    )
    expect(fillIn("curl '{address}' -o x", address, '')).toBe(`curl '${address}' -o x`)
  })

  it('show no whole token', () => {
    const device = { token: 'abc123def' } as Device
    expect(masked(`curl '${address}'`, device)).toBe("curl 'https://mio.example/sub/abc123…'")
  })

  it('end at this computer when Mio is open at a loopback address', () => {
    expect(
      ['localhost', '127.0.0.1', '[::1]', '192.168.1.2', 'mio.example'].map(isLoopback),
    ).toEqual([true, true, true, false, false])
  })
})

describe('askedFor', () => {
  const targets = [{ id: 'sing-box', name: 'sing-box' }] as Target[]

  it('names the config, and whose version it is', () => {
    expect(askedFor(visit({ name: 'sing-box' }), targets)).toBe('sing-box 配置 · 第 3 版')
    expect(askedFor(visit({ name: 'sing-box', version: 0 }), targets)).toBe('sing-box 配置')
  })

  it('names a database, or the category of one that sing-box asks for', () => {
    const geo = (name: string) => askedFor(visit({ kind: 'geo', name, version: 0 }), targets)
    expect(geo('geosite')).toBe('GeoSite 数据库')
    expect(geo('geosite-category-ads-all.srs')).toBe('GeoSite 分类 category-ads-all')
    expect(geo('geoip-cn.srs')).toBe('GeoIP 分类 cn')
  })
})

describe('devicesChanged', () => {
  const at = (id: string, profileId: string, target = 'mihomo') =>
    ({ id, profileId, target, name: id }) as Device
  const listed = (profileId: string) =>
    queryClient.getQueryData(queries.devices(profileId).queryKey)

  it('has the lists say what the server answered until they are loaded again', () => {
    queryClient.setQueryData(queries.devices('p').queryKey, [at('a', 'p'), at('b', 'p')])
    queryClient.setQueryData(queries.devices('q').queryKey, [at('c', 'q')])

    devicesChanged(at('a', 'p', 'dae'))
    expect(listed('p')).toEqual([at('a', 'p', 'dae'), at('b', 'p')])
    expect(listed('q')).toEqual([at('c', 'q')])

    devicesChanged(at('a', 'q'))
    expect(listed('p')).toEqual([at('b', 'p')])
    expect(listed('q')).toEqual([at('c', 'q'), at('a', 'q')])

    // Lists nobody has asked for are not made up.
    devicesChanged(at('d', 'r'))
    expect(listed('r')).toBeUndefined()
    queryClient.clear()
  })
})
