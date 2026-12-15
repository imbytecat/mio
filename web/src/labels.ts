import { title } from './api.ts'

// Use the same numbering in pickers and tables, independent of active filters.
export function displayNames(items: { name: string; title?: string }[]) {
  const seen = new Map<string, number>()
  const names = new Map<string, string>()
  for (const item of items) {
    const label = title(item)
    const n = (seen.get(label) ?? 0) + 1
    seen.set(label, n)
    names.set(item.name, n === 1 ? label : `${label} (${n})`)
  }
  return names
}

const builtins: Record<string, string> = {
  DIRECT: '直连',
  REJECT: '拒绝连接',
  'REJECT-DROP': '丢弃连接',
  PASS: '跳过此规则',
  COMPATIBLE: '兼容出口',
}
export function destination(value: string) {
  return Object.hasOwn(builtins, value) ? `${builtins[value]} · ${value}` : value
}
