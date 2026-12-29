import { describe, expect, it } from 'vitest'

import cases from '../../../internal/ident/testdata/cases.json'
import { fileOf, idProblem, newID, siteOf } from './ident'

/** An ID made of what there is, and of nothing else. */
const made = (text: string) => newID([], '', text, 'other')
const wanted = (cases: Record<string, string>) =>
  Object.entries(cases).map(([from, id]) => [from, id || 'other'])

describe('IDs', () => {
  it('are what the server takes for some', () => {
    expect(cases.ids.filter((id) => idProblem(id) !== null)).toEqual([])
    expect(cases.others.filter((id) => idProblem(id) === null)).toEqual([])
  })

  it('are made as on the server', () => {
    const { texts, sites, files } = cases
    expect(Object.keys(texts).map((text) => [text, made(text)])).toEqual(wanted(texts))
    expect(Object.keys(sites).map((url) => [url, made(siteOf(url))])).toEqual(wanted(sites))
    expect(Object.keys(files).map((url) => [url, made(fileOf(url))])).toEqual(wanted(files))
  })

  it('are the wanted ones where they can be, and free', () => {
    expect(newID([], 'chinaQuic', '其他')).toBe('chinaQuic')
    expect(newID([], 'GitHub 加速', '其他')).toBe('github')
    expect(newID([], '机场', '机场', 'example', 'sub')).toBe('example')
    expect(newID(['hk'], 'hk')).toBe('hk-2')
    expect(newID(['hk', 'hk-2', 'sub'], '', 'HK', 'sub')).toBe('hk-3')
    const long = 'a'.repeat(64)
    expect(newID([long], long)).toBe(`${'a'.repeat(62)}-2`)
  })
})
