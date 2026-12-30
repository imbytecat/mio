// Gives a script its console and the variables for its main function, which tell
// what is asked of them. Returns what has that function run.
(env, write, ask, done, fail) => {
  const { Response } = globalThis
  const text = (value) => {
    if (value instanceof Response) return `Response ${value.status} ${value.url}`
    try {
      return typeof value === 'object' && value !== null ? JSON.stringify(value) : String(value)
    } catch {
      return String(value)
    }
  }
  const log = (...values) => write(values.map((v) => (v instanceof Error && v.stack) || text(v)).join(' '))
  globalThis.console = { log, info: log, warn: log, error: log, debug: log }

  // What fails while the script waits for it is not in any line of it. The one
  // that asked for it is.
  const placed = (owner, name) => {
    const plain = owner[name]
    owner[name] = function (...args) {
      const { stack } = new Error()
      return plain.apply(this, args).catch((error) => {
        if (error instanceof Error && !error.stack?.includes('\n')) error.stack = `${error}\n${stack}`
        throw error
      })
    }
  }
  placed(globalThis, 'fetch')
  placed(Response.prototype, 'json')

  const asked = (name) => {
    // Anything is asked for these by JSON.stringify and await.
    if (typeof name === 'string' && !(name in Object.prototype) && name !== 'toJSON' && name !== 'then') ask(name)
  }
  const given = new Proxy(env, {
    get: (_, name) => (asked(name), env[name]),
    has: (_, name) => (asked(name), name in env),
  })

  const run = async (main) => {
    const result = await main(given)
    if (!(result instanceof Response)) return result
    if (!result.ok) throw new Error(`服务器返回 HTTP ${result.status}`)
    return result.text()
  }
  const failed = (error) => {
    if (!(error instanceof Error)) return fail(text(error), '')
    let why = ''
    let { cause } = error
    for (let left = 9; cause instanceof Error && left > 0; left--) {
      // Go has the address in front of why there is no answer.
      why = cause.message.replace(/^\w+ "[^"]*": /, '')
      cause = cause.cause
    }
    // That says it all when it is what fetch gives.
    const what = why && error.message === 'fetch failed' ? why : `${error}${why && `（${why}）`}`
    fail(what, String(error.stack))
  }
  return (main) => void run(main).then(done).catch(failed)
}
