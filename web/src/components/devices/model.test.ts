import { describe, expect, it } from 'vitest'

import { queries, queryClient } from '@/lib/query'
import type { Device, Visit } from '@/lib/types'

import { askedFor, devicesChanged, importLink, isLocal, isLoopback, masked, stateOf } from './model'

const visit = (about: Partial<Visit>) =>
  ({ kind: 'config', name: '', version: 3, client: { type: 'mobile' }, ...about }) as Visit

describe('stateOf', () => {
  const state = (lastVisit?: Visit, profileId = 'p') =>
    stateOf({ profileId, ...(lastVisit && { lastVisit }) }, 3)

  it('compares what a device got last with what is published', () => {
    expect(state()).toEqual({ tone: 'gray', text: '尚未获取配置' })
    expect(state(visit({}))).toEqual({ tone: 'green', text: '已是最新' })
    expect(state(visit({ version: 2 }))).toEqual({ tone: 'amber', text: '仍在使用第 2 版' })
  })

  it('tells of a refusal', () => {
    expect(state(visit({ version: 0, error: '配置尚未发布' }))).toEqual({
      tone: 'red',
      text: '获取失败：配置尚未发布',
    })
  })

  it('has no version of a share', () => {
    const nodes = visit({ kind: 'nodes', name: 'links', version: 0 })
    expect(state(undefined, '').text).toBe('尚未获取节点')
    expect(state(nodes, '')).toEqual({ tone: 'green', text: '已获取节点' })
    expect(state({ ...nodes, error: '此分享已停用' }, '').tone).toBe('red')
  })
})

describe('the ways into a client', () => {
  const address = 'https://mio.example/sub/abc123def'

  it('have the address and the name of the profile in a link', () => {
    const link = new URL(importLink(address, '家里 & 公司'))
    expect(link.protocol).toBe('clash:')
    expect([...link.searchParams]).toEqual([
      ['url', address],
      ['name', '家里 & 公司'],
    ])
  })

  it('show no whole token', () => {
    expect(masked({ url: address } as Device)).toBe('https://mio.example/sub/abc123…')
  })

  it('end at this computer when Mio is open at a loopback address', () => {
    const at = (host: string) => isLoopback(`http://${host}:8787/sub/abc123def`)
    expect(['localhost', '127.0.0.1', '[::1]', '192.168.1.2', 'mio.example'].map(at)).toEqual([
      true,
      true,
      true,
      false,
      false,
    ])
  })
})

it('tells addresses that only those in the same network get to', () => {
  const at = (host: string) => isLocal(`http://${host}:8787/sub/abc123def`)
  for (const host of ['192.168.1.2', '10.0.0.1', '172.20.1.1', '100.100.1.1', 'nas', 'mio.lan'])
    expect(at(host), host).toBe(true)
  for (const host of ['mio.example', '172.32.1.1', '8.8.8.8', '100.128.1.1', '[2001:db8::1]'])
    expect(at(host), host).toBe(false)
  expect(at('[fd00::1]')).toBe(true)
})

describe('askedFor', () => {
  it('says which version of the config, or which database', () => {
    expect(askedFor(visit({}))).toBe('配置 · 第 3 版')
    expect(askedFor(visit({ version: 0 }))).toBe('配置')
    expect(askedFor(visit({ kind: 'geo', name: 'geosite', version: 0 }))).toBe('GeoSite 数据库')
    expect(askedFor(visit({ kind: 'nodes', name: 'links', version: 0 }))).toBe('节点链接')
  })
})

describe('devicesChanged', () => {
  const at = (id: string, profileId: string, name = id) => ({ id, profileId, name }) as Device
  const listed = (profileId: string) =>
    queryClient.getQueryData(queries.devices(profileId).queryKey)

  it('has the lists say what the server answered until they are loaded again', () => {
    queryClient.setQueryData(queries.devices('p').queryKey, [at('a', 'p'), at('b', 'p')])
    queryClient.setQueryData(queries.devices('q').queryKey, [at('c', 'q')])

    devicesChanged(at('a', 'p', '手机'))
    expect(listed('p')).toEqual([at('a', 'p', '手机'), at('b', 'p')])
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
