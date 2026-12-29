// Gives a script its console, and gives back the params for main, which tell
// what is asked of them.
(params, write, ask) => {
  const text = (value) => {
    if (value instanceof Error) return value.stack || String(value)
    try {
      return typeof value === 'object' && value !== null ? JSON.stringify(value) : String(value)
    } catch {
      return String(value)
    }
  }
  const log = (...values) => write(values.map(text).join(' '))
  globalThis.console = { log, info: log, warn: log, error: log, debug: log }

  const asked = (name) => {
    // Anything is asked for these by JSON.stringify and await.
    if (typeof name === 'string' && !(name in Object.prototype) && name !== 'toJSON' && name !== 'then') ask(name)
  }
  return new Proxy(params, {
    get: (_, name) => (asked(name), params[name]),
    has: (_, name) => (asked(name), name in params),
  })
}
