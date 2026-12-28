import { Code, ConnectError } from '@connectrpc/connect'
import { describe, expect, it } from 'vitest'

import { queryClient } from '@/lib/query'
import type { Source } from '@/lib/types'

import { libraryChanged, saveEntry } from './use-library'

it('has previews asked for again, but not of what was only just added', () => {
  const previews = [
    ['preview-source', 'a', '{}'],
    ['preview-source', '', '{}'],
    ['ruleset-preview', 'a', '{}', ''],
    ['geosite'],
  ]
  for (const key of previews) queryClient.setQueryData(key, 'nodes')
  const outdated = () => previews.map((key) => queryClient.getQueryState(key)?.isInvalidated)
  libraryChanged('sources')
  expect(outdated()).toEqual([true, false, false, false])
  libraryChanged('rulesets', 'geo')
  expect(outdated()).toEqual([true, false, true, true])
})

describe('saveEntry', () => {
  /** A library someone else changes `times` times while this one saves. */
  function library(times: number) {
    let now = { id: 'a', rev: 1, name: 'A' } as Source
    const opened = now
    return {
      opened,
      list: { queryKey: ['a library', String(times)], queryFn: () => Promise.resolve([now]) },
      write: async ({ rev }: Source) => {
        if (times > 0) {
          times--
          now = { ...now, rev: now.rev + 1 }
        }
        if (rev !== now.rev) throw new ConnectError('changed', Code.Aborted)
        return (now = { ...now, rev: rev + 1, name: 'mine' })
      },
    }
  }

  it('saves an entry nobody else changed', async () => {
    const { opened, list, write } = library(0)
    const asked = () => Promise.reject(new Error('asked'))
    expect(await saveEntry(list, opened, write, asked)).toMatchObject({ name: 'mine', rev: 2 })
  })

  it('saves over the changes of someone else as long as it may', async () => {
    const { opened, list, write } = library(2)
    let asked = 0
    const may = () => Promise.resolve(++asked < 3)
    expect(await saveEntry(list, opened, write, may)).toMatchObject({ name: 'mine', rev: 4 })
    expect(asked).toBe(2)
  })

  it('leaves the changes of someone else when it may not', async () => {
    const { opened, list, write } = library(1)
    expect(await saveEntry(list, opened, write, () => Promise.resolve(false))).toBeNull()
    expect(await list.queryFn()).toMatchObject([{ name: 'A', rev: 2 }])
  })

  it('fails for an entry that is gone, and for anything else', async () => {
    const { opened, write } = library(1)
    const list = { queryKey: ['nothing'], queryFn: () => Promise.resolve([]) }
    await expect(saveEntry(list, opened, write)).rejects.toThrow('changed')
    const broken = () => Promise.reject(new ConnectError('no', Code.InvalidArgument))
    await expect(saveEntry(list, opened, broken)).rejects.toThrow('no')
  })
})
