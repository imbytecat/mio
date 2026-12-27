import type { ComponentProps, ReactNode } from 'react'

import { settingId } from '@/components/form/fields'
import { SectionHeader } from '@/components/ui/misc'

import type { GroupView } from './model'

/** What shows a setting of a group, for the problems that lead to it, see useShownSetting. */
export const shows = ({ index }: GroupView, ...at: [string, number?]) => ({
  'data-setting': settingId(['proxy-groups', index, ...at.filter((key) => key !== undefined)]),
})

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
