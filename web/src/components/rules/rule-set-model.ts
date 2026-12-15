import type { RuleSetView, SkipKind } from '@/lib/types'

export type Kind = 'http' | 'inline'
export type Behavior = 'domain' | 'ipcidr' | 'classical'

export const BEHAVIORS: Behavior[] = ['domain', 'ipcidr', 'classical']

export const BEHAVIOR: Record<Behavior, { label: string; hint: string }> = {
  domain: { label: '域名', hint: '只放域名，Mihomo 匹配得最快' },
  ipcidr: { label: 'IP 段', hint: '只放 IP 段，规则里通常配合 no-resolve 使用' },
  classical: { label: '完整规则', hint: '什么规则都能放，例如 DOMAIN-KEYWORD、PROCESS-NAME' },
}

export const SKIP_KIND: Record<SkipKind, { label: string; tone: 'warning' | 'outline' }> = {
  misfit: { label: '内容类型不符', tone: 'warning' },
  unsupported: { label: 'Mihomo 不支持', tone: 'warning' },
  invalid: { label: '无法识别', tone: 'warning' },
  ignored: { label: '已忽略', tone: 'outline' },
}

export function isBehavior(v: string): v is Behavior {
  return (BEHAVIORS as string[]).includes(v)
}

/** The lines of a payload typed into the editor. */
export function payloadLines(text: string): string[] {
  return text
    .split('\n')
    .map((l) => l.trim())
    .filter(Boolean)
}

/**
 * The rule-provider the preview reads: the saved settings, such as a
 * header, with the form's changes on top.
 */
export function previewProvider(
  saved: Record<string, unknown> | undefined,
  form: { kind: Kind; behavior: Behavior; url: string; payload: string },
): Record<string, unknown> {
  const provider: Record<string, unknown> = { ...saved, type: form.kind, behavior: form.behavior }
  if (form.kind === 'http') {
    delete provider['payload']
    provider['url'] = form.url.trim()
  } else {
    delete provider['url']
    provider['payload'] = payloadLines(form.payload)
  }
  return provider
}

/**
 * The behavior that uses more lines than the current one, with how many
 * more; null when the current one is as good.
 */
export function betterBehavior(
  view: Pick<RuleSetView, 'fit' | 'keeps'>,
  current: Behavior,
): { behavior: Behavior; gain: number } | null {
  const fit = view.fit
  if (!fit || fit === current) return null
  const gain = (view.keeps[fit] ?? 0) - (view.keeps[current] ?? 0)
  return gain > 0 ? { behavior: fit, gain } : null
}

/** Total lines skipped, from grouped reasons. */
export function skippedLines(view: Pick<RuleSetView, 'skipped'>): number {
  return view.skipped.reduce((n, g) => n + g.count, 0)
}
