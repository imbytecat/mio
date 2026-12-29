import { describe, expect, it } from 'vitest'

import guide from '../../../../docs/config.md?raw'
import { DATA_EXAMPLE, PAGE_EXAMPLE, variablesOf } from './script'

describe('the examples of scripts', () => {
  const env = { username: 'me', password: 'x' }
  const node = { name: 'Hong Kong', type: 'socks5', server: 'hk.example', port: 1080, ...env }
  const run = async (code: string, content: string): Promise<unknown> => {
    const { main } = await import(
      `data:text/javascript,${encodeURIComponent(`${code}export { main }`)}`
    )
    return main(content, env)
  }

  it('find the nodes in a page and in what an API answers', async () => {
    const row = '<tr>\n<td><img src="hk.png"> Hong Kong</td><td>hk.example</td><td>1080</td></tr>'
    const page = `<table><tr><th>Name</th><th>Server</th><th>Port</th></tr>${row}</table>`
    expect(await run(PAGE_EXAMPLE, page)).toEqual([node])
    const data = [{ name: 'Hong Kong', host: 'hk.example', port: 1080 }]
    expect(await run(DATA_EXAMPLE, JSON.stringify(data))).toEqual([node])
  })

  it('are the same in the guide', () => {
    const code = PAGE_EXAMPLE.slice(PAGE_EXAMPLE.indexOf('function main'))
    expect(guide).toContain(`\`\`\`js\n${code}\`\`\``)
  })
})

describe('the variables of a script', () => {
  const filled = { value: 'x', secret: true }
  const variables = { password: filled, old: filled, emptied: { ...filled, value: '' } }
  const form = { script: 'function main() {}', variables }

  it('are those it asks for, in its order, beside what is left from another one', () => {
    const asked = ['username', 'password']
    expect(variablesOf(form, asked)).toEqual({ names: asked, unused: ['old'] })
    // It may fail before it gets to all of them.
    const names = [...asked, 'token']
    expect(variablesOf(form, asked, ['token'])).toEqual({ names, unused: ['old'] })
    expect(variablesOf({ ...form, script: ' ' }, asked)).toEqual({ names: [], unused: [] })
  })

  it('may all be in use until it ran', () => {
    const names = ['password', 'old', 'emptied']
    expect(variablesOf(form, null)).toEqual({ names, unused: [] })
    expect(variablesOf(form, null, ['token'])).toEqual({ names: [...names, 'token'], unused: [] })
  })
})
