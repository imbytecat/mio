import { describe, expect, it } from 'vitest'

import guide from '../../../../docs/config.md?raw'
import { addressIn, exampleFor, isExample, lacksAddress, mentioned, variablesOf } from './script'

describe('the examples of scripts', () => {
  const env = { username: 'me', password: 'x' }
  const node = { name: 'Hong Kong', type: 'socks5', server: 'hk.example', port: 1080, ...env }
  const address = "https://vpn.example/servers?for='me'"
  const row = '<tr>\n<td><img src="hk.png"> Hong Kong</td><td>hk.example</td><td>1080</td></tr>'
  const page = `<table><tr><th>Name</th><th>Server</th><th>Port</th></tr>${row}</table>`
  const data = JSON.stringify([{ name: 'Hong Kong', host: 'hk.example', port: 1080 }])
  const list = '# 1 server\r\nhk.example:1080\r\n'

  const run = async (code: string, content: string): Promise<unknown> => {
    const fetch = (url: string) =>
      Promise.resolve(new Response(decodeURI(url) === address ? content : ''))
    const { of } = await import(
      `data:text/javascript,${encodeURIComponent(`export const of = (fetch) => { ${code}return main }`)}`
    )
    return of(fetch)(env)
  }

  it('find the nodes in a page, in what an API answers and in a list', async () => {
    for (const [content, name] of [
      [page, 'Hong Kong'],
      [data, 'Hong Kong'],
      [list, 'hk.example'],
    ] as const) {
      const example = exampleFor(address, content)
      expect(await run(example, content)).toEqual([{ ...node, name }])
      expect(isExample(example)).toBe(true)
      expect(isExample(example.replace("'socks5'", "'http'"))).toBe(false)
      expect(addressIn(example)).toBe('https://vpn.example/servers?for=%27me%27')
    }
    // There is most to see in a page.
    expect(exampleFor(address)).toBe(exampleFor(address, page))
  })

  it('wait for an address', () => {
    const example = exampleFor('')
    expect(lacksAddress(example)).toBe(true)
    expect(addressIn(example)).toBe('')
    expect(isExample(example)).toBe(true)
    const filled = example.replace('https://example.com/servers', 'https://vpn.example/')
    expect(lacksAddress(filled)).toBe(false)
    expect(isExample(filled)).toBe(true)
    expect(isExample('')).toBe(false)
  })

  it('are the same in the guide', () => {
    const example = exampleFor('')
    const code = example.slice(example.indexOf('async function main'))
    expect(guide).toContain(`\`\`\`js\n${code}\`\`\``)
  })
})

describe('the variables of a script', () => {
  const filled = { value: 'x', secret: true }
  const variables = { password: filled, old: filled, emptied: { ...filled, value: '' } }
  const form = { script: 'function main() {}', variables }

  it('are read from env', () => {
    for (const [script, names] of [
      ["async function main(env) { env.b; env['a-1']; env?.c; env.b }", ['b', 'a-1', 'c']],
      [
        'async function main({ user, password: pw = 1, "x y": z, ...rest }) {}',
        ['user', 'password', 'x y'],
      ],
      ['const main = async ({ user }) => {}', ['user']],
      ['const { user, token } = env', ['user', 'token']],
      ['// env.off\nconst environment = my_env.x + process.environment.y', []],
      [exampleFor(''), ['username', 'password']],
    ] as const)
      expect(mentioned(script)).toEqual(names)
  })

  it('are those it asks for, in its order, beside what is left from another one', () => {
    const asked = ['username', 'password']
    expect(variablesOf(form, asked)).toEqual({ names: asked, unused: ['old'] })
    // It may fail before it gets to all of them, or have more by now.
    const names = [...asked, 'token']
    expect(variablesOf(form, asked, ['token'])).toEqual({ names, unused: ['old'] })
    expect(variablesOf({ ...form, script: 'env.old' }, asked)).toEqual({
      names: ['old', ...asked],
      unused: [],
    })
    expect(variablesOf({ ...form, script: ' ' }, asked)).toEqual({ names: [], unused: [] })
  })

  it('may all be in use until it ran', () => {
    const names = ['password', 'old', 'emptied']
    expect(variablesOf(form, null)).toEqual({ names, unused: [] })
    expect(variablesOf(form, null, ['token'])).toEqual({ names: [...names, 'token'], unused: [] })
  })
})
