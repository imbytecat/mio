import { afterEach, expect, it, vi } from 'vitest'

import type { Diagnostic } from '@/lib/types'
import { useEditor } from '@/store/editor'

import { remedyOf } from './remedy'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), dismiss: vi.fn() } }))

afterEach(() => useEditor.setState(useEditor.getInitialState()))

const problem = (more: Partial<Diagnostic>): Diagnostic => ({
  level: 'error',
  path: ['proxy-providers', '甲'],
  message: '',
  ...more,
})

it('turns UDP on for the sources that are without', () => {
  const node = (provider: string, type: string, udp: boolean) => {
    return { name: type, provider, type, udp }
  }
  useEditor.setState({
    text: `proxy-providers:
  甲: { type: http, url: mio://sources/a }
  乙:
    type: http
    url: mio://sources/b
    override:
      udp: false # 旧的
  丙: { type: http, url: mio://sources/c }
  丁: { type: http, url: mio://sources/d }
`,
    inspection: {
      diagnostics: [],
      providers: {},
      ruleSets: {},
      groups: {},
      nodes: [
        node('甲', 'ss', false),
        node('甲', 'tuic', true),
        node('乙', 'trojan', false),
        // Those of one are with it, that of the other cannot be.
        node('丙', 'ss', true),
        node('丁', 'http', false),
        node('丁', 'ssh', false),
        node('走了', 'ss', false),
      ],
    },
  })
  const remedy = remedyOf(problem({ level: 'warning', path: ['rules', 0], fix: 'udp' }))
  expect(remedy?.label).toBe('开启 UDP')
  remedy?.run()
  expect(useEditor.getState().text).toBe(`proxy-providers:
  甲: { type: http, url: mio://sources/a, override: { udp: true } }
  乙:
    type: http
    url: mio://sources/b
    override:
      udp: true # 旧的
  丙: { type: http, url: mio://sources/c }
  丁: { type: http, url: mio://sources/d }
`)
})

it('takes a source out of the config that there is nothing of', () => {
  useEditor.setState({
    text: `proxy-providers:
  甲: { type: http, url: mio://sources/a }
  乙: { type: http, url: mio://sources/b }
proxy-groups:
  - { name: G, type: select, use: [甲, 乙] }
`,
  })
  const remedy = remedyOf(problem({ code: 'unavailable' }))
  expect(remedy?.label).toBe('从配置中移除')
  remedy?.run()
  expect(useEditor.getState().text).toBe(`proxy-providers:
  乙: { type: http, url: mio://sources/b }
proxy-groups:
  - { name: G, type: select, use: [乙] }
`)
})

it('has none for other problems', () => {
  expect(remedyOf(problem({ code: 'missing-source' }))).toBeDefined()
  for (const more of [
    { code: 'unused-source' },
    { code: 'unavailable', path: ['rule-providers', '甲'] },
    // It may still come.
    { code: 'unavailable', level: 'warning' as const },
    { fix: 'adopt' as const },
  ])
    expect(remedyOf(problem(more))).toBeUndefined()
})
