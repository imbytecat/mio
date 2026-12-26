import type { ComponentProps, ReactNode } from 'react'

import { settingId } from '@/components/form/fields'
import { messagesOf, onItsPage } from '@/components/problems'
import { CommitInput, intProblem } from '@/components/ui/commit-input'
import { Field } from '@/components/ui/field'
import { SectionHeader } from '@/components/ui/misc'
import { diagnosticsAt, useDiagnostics, useDoc } from '@/store/editor'

import type { GroupView } from './model'

/** What shows a setting of a group, for the problems that lead to it, see useShownSetting. */
export const shows = ({ index }: GroupView, ...at: [string, number?]) => ({
  'data-setting': settingId(['proxy-groups', index, ...at.filter((key) => key !== undefined)]),
})

/** A field for a setting of a group, with what is wrong with what is written there. */
export function SettingField({
  of,
  at,
  ...field
}: { of: GroupView; at: string } & Omit<ComponentProps<typeof Field>, 'error'>) {
  const problems = diagnosticsAt(useDiagnostics(), 'proxy-groups', of.index, at)
  const wrong = problems.filter((d) => d.level === 'error')
  const error = messagesOf(onItsPage(useDoc(), wrong)).join('；')
  return <Field {...field} {...shows(of, at)} error={error} />
}

/** A whole number field; empty means the default. */
export function NumberInput({
  value,
  onCommit,
  unit,
  max,
  placeholder,
}: {
  value: string
  onCommit: (value: number | undefined) => void
  unit: string
  max?: number
  placeholder: string
}) {
  return (
    <div className="flex items-start gap-2">
      <CommitInput
        placeholder={placeholder}
        inputMode="numeric"
        value={value}
        validate={(text) => intProblem(text, 0, max)}
        onCommit={(text) => onCommit(text === '' ? undefined : Number(text))}
      />
      <span className="shrink-0 pt-2 text-sm text-muted-foreground">{unit}</span>
    </div>
  )
}

/** A titled part of the editor, separated by a hairline. */
export function Section({
  shown,
  children,
  ...header
}: ComponentProps<typeof SectionHeader> & {
  /** What it is found by. */
  shown?: ReturnType<typeof shows>
  children: ReactNode
}) {
  return (
    <section
      {...shown}
      className="grid grid-cols-1 gap-4 border-t py-5 first:border-t-0 first:pt-0"
    >
      <SectionHeader {...header} />
      {children}
    </section>
  )
}
