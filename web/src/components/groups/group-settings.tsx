import { AlertTriangleIcon } from 'lucide-react'
import type { ReactNode } from 'react'
import { isScalar, stringify } from 'yaml'

import { OutboundPicker } from '@/components/outbound-picker'
import { Button } from '@/components/ui/button'
import { Field } from '@/components/ui/input'
import { Select, Switch } from '@/components/ui/menu'
import { setValue } from '@/lib/yaml'

import { CommitInput, NumberInput, Section, SwitchRow } from './fields'
import { editGroup, inertKeys, REMOVED_KEYS, setFlag, STRATEGIES, type GroupView } from './model'

const AUTO_TYPES = ['url-test', 'fallback', 'load-balance']
const SELECT_TEST_KEYS = [
  'url',
  'interval',
  'timeout',
  'lazy',
  'expected-status',
  'max-failed-times',
]
export const DEFAULT_TEST_URL = 'https://www.gstatic.com/generate_204'

/** Automatic groups test their members; a select group only when told to. */
export function showsTestSettings(group: GroupView): boolean {
  return AUTO_TYPES.includes(group.type) || SELECT_TEST_KEYS.some((k) => group.node.has(k))
}

function urlProblem(v: string): string | null {
  const t = v.trim()
  if (!t) return null
  return /^https?:\/\/\S+$/i.test(t) ? null : '请填写 http:// 或 https:// 开头的网址'
}

/** Mihomo's expected-status: *, 204, 200/204 or ranges such as 200-299. */
function statusProblem(v: string): string | null {
  const t = v.trim()
  if (!t || t === '*') return null
  const parts = t.replaceAll(',', '/').split('/').filter(Boolean)
  if (parts.length > 28) return '最多 28 段'
  const ok = parts.every((p) => /^\s*\d{1,5}\s*(-\s*\d{1,5}\s*)?$/.test(p))
  return ok ? null : '格式如 204、200/204 或 200-299'
}

function Notice({ children, action }: { children: ReactNode; action?: ReactNode }) {
  return (
    <div className="flex items-start gap-2 rounded-lg bg-warning/10 px-3 py-2 text-[13px]">
      <AlertTriangleIcon className="mt-0.5 size-4 shrink-0 text-warning" />
      <span className="min-w-0 flex-1 leading-relaxed">{children}</span>
      {action}
    </div>
  )
}

// ---------------------------------------------------------------------------

function Strategy({ group }: { group: GroupView }) {
  const ref = { index: group.index, name: group.name }
  const value = group.strategy || 'consistent-hashing'
  const options = STRATEGIES.map((s) => ({ value: s.value, label: s.label, hint: s.hint }))
  if (!options.some((o) => o.value === value)) {
    options.push({ value, label: `${value}（无效）`, hint: 'Mihomo 不认识这个值' })
  }
  return (
    <>
      <Field label="分配方式" htmlFor="group-strategy">
        <Select
          id="group-strategy"
          value={value}
          options={options}
          onChange={(v) =>
            editGroup(ref, `修改「${group.name}」的分配方式`, (doc, node) => {
              const keep = v !== 'consistent-hashing' || node.has('strategy')
              setValue(doc, node, 'strategy', keep ? v : undefined)
              if (v === 'round-robin') node.delete('hash-key')
            })
          }
        />
      </Field>
      {value !== 'round-robin' && (
        <SwitchRow
          label="按登录用户分配"
          hint="连接带有入站用户名时（例如设置了 authentication），同一个用户总走同一个成员。"
          control={
            <Switch
              checked={group.hashKey === 'in-user'}
              aria-label="按登录用户分配"
              onCheckedChange={(on) =>
                editGroup(
                  ref,
                  `${on ? '打开' : '关闭'}「${group.name}」的按用户分配`,
                  (doc, node) => setValue(doc, node, 'hash-key', on ? 'in-user' : undefined),
                )
              }
            />
          }
        />
      )}
      {group.hashKey !== '' && (value === 'round-robin' || group.hashKey !== 'in-user') && (
        <Notice
          action={
            <Button
              variant="outline"
              size="xs"
              onClick={() =>
                editGroup(ref, `删除「${group.name}」的 hash-key`, (_doc, node) =>
                  node.delete('hash-key'),
                )
              }
            >
              移除
            </Button>
          }
        >
          {value === 'round-robin'
            ? '轮流使用时不能设置 hash-key，Mihomo 会拒绝加载。'
            : `hash-key 只支持 in-user，「${group.hashKey}」会让 Mihomo 拒绝加载。`}
        </Notice>
      )}
    </>
  )
}

export function TestSection({ group }: { group: GroupView }) {
  const ref = { index: group.index, name: group.name }
  const set = (key: string, label: string) => (v: string | number | undefined) =>
    editGroup(ref, `修改「${group.name}」的${label}`, (doc, node) => setValue(doc, node, key, v))
  const auto = AUTO_TYPES.includes(group.type)

  return (
    <Section
      title="测速"
      description={
        auto
          ? '定时测试成员的延迟，用来挑选或跳过成员。留空的项使用 Mihomo 的默认值。'
          : '手动选择不会自动切换成员，这些设置只影响测速。'
      }
    >
      <div className="grid gap-x-4 gap-y-5 sm:grid-cols-2">
        <Field
          label="测速网址"
          htmlFor="group-url"
          className="sm:col-span-2"
          hint="留空时使用代理集合的测速网址，没有则用 generate_204。"
        >
          <CommitInput
            id="group-url"
            mono
            inputMode="url"
            value={group.url}
            placeholder={DEFAULT_TEST_URL}
            validate={urlProblem}
            onCommit={(v) => set('url', '测速网址')(v.trim() || undefined)}
          />
        </Field>
        <Field
          label="测速间隔"
          htmlFor="group-interval"
          hint={
            auto ? '留空为 300 秒，代理集合的节点按代理集合自己的设置。' : '留空表示不定时测速。'
          }
        >
          <NumberInput
            id="group-interval"
            value={group.interval}
            unit="秒"
            placeholder="300"
            onCommit={set('interval', '测速间隔')}
          />
        </Field>
        <Field label="超时" htmlFor="group-timeout" hint="超过这个时间算失败，留空为 5000 毫秒。">
          <NumberInput
            id="group-timeout"
            value={group.timeout}
            unit="毫秒"
            placeholder="5000"
            onCommit={set('timeout', '测速超时')}
          />
        </Field>
        <Field
          label="算作成功的状态码"
          htmlFor="group-status"
          hint="如 204、200/204 或 200-299，留空表示任何状态码都算成功。"
        >
          <CommitInput
            id="group-status"
            mono
            value={group.expectedStatus}
            placeholder="*"
            validate={statusProblem}
            onCommit={(v) => set('expected-status', '期望状态码')(v.trim() || undefined)}
          />
        </Field>
        <Field
          label="失败几次后重新测速"
          htmlFor="group-failed"
          hint="连接连续失败达到这个次数时立即测速，留空为 5。"
        >
          <NumberInput
            id="group-failed"
            value={group.maxFailedTimes}
            placeholder="5"
            onCommit={set('max-failed-times', '失败次数')}
          />
        </Field>
        {group.type === 'url-test' && (
          <Field
            label="切换容差"
            htmlFor="group-tolerance"
            hint="更快的成员要快出这么多才切换，避免来回跳。留空为 0。"
          >
            <NumberInput
              id="group-tolerance"
              value={group.tolerance}
              unit="毫秒"
              placeholder="0"
              max={65535}
              onCommit={set('tolerance', '切换容差')}
            />
          </Field>
        )}
      </div>
      <SwitchRow
        label="闲置时暂停测速"
        hint="一个测速间隔内没有连接用到这个策略组时，跳过这次测速。默认打开。"
        control={
          <Switch
            checked={group.lazy}
            aria-label="闲置时暂停测速"
            onCheckedChange={(on) =>
              editGroup(
                ref,
                `${on ? '打开' : '关闭'}「${group.name}」的闲置时暂停测速`,
                (doc, node) => setFlag(doc, node, 'lazy', on, true),
              )
            }
          />
        }
      />
      {group.type === 'load-balance' && <Strategy group={group} />}
    </Section>
  )
}

// ---------------------------------------------------------------------------

function preview(v: unknown): string {
  if (isScalar(v)) return String(v.value)
  const text = stringify(v, { flow: true }).trim()
  return text.length > 80 ? `${text.slice(0, 80)}…` : text
}

export function AdvancedSection({ group, onReveal }: { group: GroupView; onReveal: () => void }) {
  const ref = { index: group.index, name: group.name }
  const remove = (key: string) =>
    editGroup(ref, `删除「${group.name}」的 ${key}`, (_doc, node) => node.delete(key))
  const inert = inertKeys(group)
  const extra = [...inert, ...group.other]

  return (
    <Section title="高级">
      <Field
        label="没有成员时"
        hint="例如订阅全部失效时，连接交给这个出口。默认 COMPATIBLE，相当于直连。"
        aside={
          group.emptyFallback && (
            <Button
              variant="ghost"
              size="xs"
              className="text-muted-foreground"
              onClick={() => remove('empty-fallback')}
            >
              恢复默认
            </Button>
          )
        }
      >
        <OutboundPicker
          value={group.emptyFallback}
          include={['builtins', 'proxies']}
          placeholder="COMPATIBLE（默认）"
          onChange={(name) =>
            editGroup(ref, `修改「${group.name}」没有成员时的出口`, (doc, node) =>
              setValue(doc, node, 'empty-fallback', name),
            )
          }
        />
      </Field>
      <SwitchRow
        label="不接 UDP"
        hint="UDP 连接会跳过指向这个策略组的规则，继续匹配后面的规则。"
        control={
          <Switch
            checked={group.disableUdp}
            aria-label="不接 UDP"
            onCheckedChange={(on) =>
              editGroup(ref, `${on ? '打开' : '关闭'}「${group.name}」的不接 UDP`, (doc, node) =>
                setFlag(doc, node, 'disable-udp', on),
              )
            }
          />
        }
      />
      <SwitchRow
        label="在面板中隐藏"
        hint="Mihomo 的面板和客户端不显示这个策略组，规则照常可以用它。"
        control={
          <Switch
            checked={group.hidden}
            aria-label="在面板中隐藏"
            onCheckedChange={(on) =>
              editGroup(ref, `${on ? '隐藏' : '显示'}策略组「${group.name}」`, (doc, node) =>
                setFlag(doc, node, 'hidden', on),
              )
            }
          />
        }
      />
      <Field label="图标" htmlFor="group-icon" hint="客户端里显示的图标网址。">
        <CommitInput
          id="group-icon"
          mono
          inputMode="url"
          value={group.icon}
          placeholder="https://…"
          onCommit={(v) =>
            editGroup(ref, `修改「${group.name}」的图标`, (doc, node) =>
              setValue(doc, node, 'icon', v.trim() || undefined),
            )
          }
        />
      </Field>

      {group.removed.map((key) => (
        <Notice
          key={key}
          action={
            <Button variant="outline" size="xs" onClick={() => remove(key)}>
              移除
            </Button>
          }
        >
          {REMOVED_KEYS[key]}。
        </Notice>
      ))}

      {extra.length > 0 && (
        <div className="grid gap-2">
          <div className="flex items-center justify-between gap-3">
            <span className="text-[13px] font-medium">其他字段</span>
            <Button variant="ghost" size="xs" className="text-muted-foreground" onClick={onReveal}>
              在 YAML 中编辑
            </Button>
          </div>
          <ul className="overflow-hidden rounded-lg border">
            {extra.map((key) => (
              <li
                key={key}
                className="flex min-h-9 items-center gap-3 border-b px-3 py-1.5 text-sm last:border-b-0"
              >
                <span className="shrink-0 font-mono text-[12.5px]">{key}</span>
                <span className="min-w-0 flex-1 truncate font-mono text-[12.5px] text-muted-foreground">
                  {preview(group.node.get(key, true))}
                </span>
                <span className="shrink-0 text-xs text-muted-foreground">
                  {inert.includes(key) ? '当前类型不使用' : 'Mihomo 不使用'}
                </span>
                <Button variant="ghost" size="xs" onClick={() => remove(key)}>
                  删除
                </Button>
              </li>
            ))}
          </ul>
        </div>
      )}
    </Section>
  )
}
