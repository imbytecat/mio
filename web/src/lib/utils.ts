import { clsx, type ClassValue } from 'clsx'
import { twMerge } from 'tailwind-merge'

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs))
}

export function formatBytes(n: number): string {
  if (!Number.isFinite(n) || n <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB']
  const i = Math.min(units.length - 1, Math.floor(Math.log(n) / Math.log(1024)))
  const v = n / 1024 ** i
  return `${v >= 100 || i === 0 ? v.toFixed(0) : v.toFixed(1)} ${units[i]}`
}

const relative = new Intl.RelativeTimeFormat('zh-CN', { numeric: 'auto' })

/** "3 分钟前", "昨天" … for unix seconds. */
export function timeAgo(unix: number, now = Date.now()): string {
  if (!unix) return '从未'
  const diff = unix * 1000 - now
  const abs = Math.abs(diff)
  const steps: [number, Intl.RelativeTimeFormatUnit][] = [
    [60_000, 'second'],
    [3_600_000, 'minute'],
    [86_400_000, 'hour'],
    [2_592_000_000, 'day'],
    [31_536_000_000, 'month'],
  ]
  if (abs < 45_000) return '刚刚'
  const units: Record<string, number> = {
    second: 1000,
    minute: 60_000,
    hour: 3_600_000,
    day: 86_400_000,
    month: 2_592_000_000,
    year: 31_536_000_000,
  }
  for (const [limit, unit] of steps) {
    if (abs < limit) return relative.format(Math.round(diff / units[unit]!), unit)
  }
  return relative.format(Math.round(diff / units.year!), 'year')
}

const dateTime = new Intl.DateTimeFormat('zh-CN', {
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
})

export function formatTime(unix: number): string {
  return unix ? dateTime.format(new Date(unix * 1000)) : '—'
}

const dateOnly = new Intl.DateTimeFormat('zh-CN', {
  year: 'numeric',
  month: 'long',
  day: 'numeric',
})

export function formatDate(unix: number): string {
  return unix ? dateOnly.format(new Date(unix * 1000)) : '—'
}

export const isMac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform)
export const modKey = isMac ? '⌘' : 'Ctrl'

/** Copies text, falling back to a hidden textarea on plain-HTTP origins. */
export async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text)
    return true
  } catch {
    // A modal traps focus. A textarea outside it can lose selection while
    // execCommand still reports success.
    const previous = document.activeElement
    const container =
      previous?.closest('[role="dialog"], [role="alertdialog"]') ??
      document.querySelector('[role="dialog"][data-state="open"]') ??
      document.body
    const area = document.createElement('textarea')
    area.value = text
    area.readOnly = true
    area.tabIndex = -1
    area.style.position = 'fixed'
    area.style.top = '0'
    area.style.opacity = '0'
    container.append(area)
    try {
      area.focus({ preventScroll: true })
      area.select()
      return (
        document.activeElement === area &&
        area.selectionStart === 0 &&
        area.selectionEnd === area.value.length &&
        document.execCommand('copy')
      )
    } catch {
      return false
    } finally {
      area.value = ''
      area.remove()
      if (previous instanceof HTMLElement) previous.focus({ preventScroll: true })
    }
  }
}

/** A file name for a config, safe on every system. */
export function yamlFileName(name: string): string {
  const safe = name.replace(/[\\/:*?"<>|\s]+/g, ' ').trim()
  return `${safe || 'config'}.yaml`
}

/** Saves YAML as a file through the browser. */
export function saveYAML(fileName: string, text: string) {
  const url = URL.createObjectURL(new Blob([text], { type: 'application/yaml;charset=utf-8' }))
  const a = document.createElement('a')
  a.href = url
  a.download = fileName
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
