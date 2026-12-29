import { describe, expect, it } from 'vitest'

import guide from '../../../../docs/config.md?raw'
import { DATA_EXAMPLE, isSecret, PAGE_EXAMPLE, paramsOf } from './script'

describe('the examples of scripts', () => {
  const params = { username: 'me', password: 'x' }
  const node = { name: 'Hong Kong', type: 'socks5', server: 'hk.example', port: 1080, ...params }
  const run = async (code: string, content: string): Promise<unknown> => {
    const { main } = await import(
      `data:text/javascript,${encodeURIComponent(`${code}export { main }`)}`
    )
    return main(content, params)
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

describe('the params of a script', () => {
  const form = { script: 'function main() {}', params: { password: 'x', old: 'x', emptied: '' } }

  it('are those it asks for, in its order, beside what is left from another one', () => {
    const asked = ['username', 'password']
    expect(paramsOf(form, asked)).toEqual({ names: asked, unused: ['old'] })
    // It may fail before it gets to all of them.
    const names = [...asked, 'token']
    expect(paramsOf(form, asked, ['token'])).toEqual({ names, unused: ['old'] })
    expect(paramsOf({ ...form, script: ' ' }, asked)).toEqual({ names: [], unused: [] })
  })

  it('may all be in use until it ran', () => {
    const names = ['password', 'old', 'emptied']
    expect(paramsOf(form, null)).toEqual({ names, unused: [] })
    expect(paramsOf(form, null, ['token'])).toEqual({ names: [...names, 'token'], unused: [] })
  })

  it('are hidden where they are secret', () => {
    expect(['password', 'PASS', 'apiKey', 'access_token', 'psk', '密码'].every(isSecret)).toBe(true)
    expect(['username', 'user', 'region', '地区'].some(isSecret)).toBe(false)
  })
})
