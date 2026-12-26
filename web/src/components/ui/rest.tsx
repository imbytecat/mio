import { useState } from 'react'

import { formatCount } from '@/lib/utils'

import { Button } from './button'

/** Shows the first ones of a long list, and the others when asked. */
export function useRest(
  count: number,
  first: number,
  {
    unit = '项',
    force = false,
  }: {
    unit?: string
    /** Shows all of them, as when something is wrong with one further down. */
    force?: boolean
  } = {},
) {
  const [open, setOpen] = useState(false)
  // A button in the place of a line or two would say less than these.
  const long = count > first + 2
  return {
    /** How many to show. */
    shown: long && !open && !force ? first : count,
    showAll: () => setOpen(true),
    /** The button for the others, when there are any. */
    more: long && !force && (
      <Button
        variant="ghost"
        size="xs"
        className="justify-self-start font-normal text-muted-foreground"
        onClick={() => setOpen(!open)}
      >
        {open ? '收起' : `展开其余 ${formatCount(count - first)} ${unit}`}
      </Button>
    ),
  }
}
