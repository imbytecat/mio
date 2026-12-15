import { create } from 'zustand'

export type Theme = 'light' | 'dark' | 'system'

const KEY = 'mio-theme'
const media =
  typeof window !== 'undefined' ? window.matchMedia('(prefers-color-scheme: dark)') : null

function stored(): Theme {
  const v = localStorage.getItem(KEY)
  return v === 'light' || v === 'dark' ? v : 'system'
}

export const useTheme = create<{ theme: Theme }>(() => ({ theme: 'system' }))

function paint(theme: Theme) {
  const dark = theme === 'dark' || (theme === 'system' && Boolean(media?.matches))
  document.documentElement.classList.toggle('dark', dark)
}

export function initTheme() {
  const theme = stored()
  useTheme.setState({ theme })
  paint(theme)
  media?.addEventListener('change', () => paint(useTheme.getState().theme))
}

export function setTheme(theme: Theme) {
  if (theme === 'system') localStorage.removeItem(KEY)
  else localStorage.setItem(KEY, theme)
  useTheme.setState({ theme })
  paint(theme)
}

export function cycleTheme() {
  const order: Theme[] = ['system', 'light', 'dark']
  const next = order[(order.indexOf(useTheme.getState().theme) + 1) % order.length]!
  setTheme(next)
  return next
}
