import {
  createContext,
  useContext,
  useEffect,
  useId,
  useReducer,
  useRef,
  type ComponentProps,
  type ReactNode,
} from 'react'

import { cn } from '@/lib/utils'

/** What ties a control to its label, and to what is said about it. */
interface Ties {
  id: string
  'aria-describedby': string | undefined
  'aria-invalid': true | undefined
}

/** For the control in a field. There is none for a group of them, nor in a window of its own. */
export const FieldContext = createContext<Ties | null>(null)

/** What a control has to have on it, for the field it is in. Its own props go behind that. */
export const useField = (): Ties | null => useContext(FieldContext)

/**
 * The attributes of the parts of a field. A group has several controls, each
 * with a name of its own, or one a label cannot point at.
 */
export function useFieldParts({
  group = false,
  hint,
  problem,
  invalid,
}: {
  group?: boolean | undefined
  /** Whether there is a hint, and something to say about what is wrong. */
  hint: boolean
  problem: boolean
  invalid: boolean
}) {
  const id = useId()
  const [label, note, reason] = [`${id}-label`, `${id}-hint`, `${id}-problem`]
  const about = [hint && note, problem && reason].filter(Boolean).join(' ') || undefined
  return {
    root: group ? { role: 'group', 'aria-labelledby': label, 'aria-describedby': about } : {},
    Label: group ? ('span' as const) : ('label' as const),
    label: group ? { id: label } : { htmlFor: id },
    hint: { id: note },
    problem: { id: reason },
    control: group ? null : { id, 'aria-describedby': about, 'aria-invalid': invalid || undefined },
  }
}

/** On what a form says is wrong when that is about none of its fields. */
export const PROBLEM = { 'data-problem': '' }

/**
 * For a form that only says what is wrong once it is sent: `refuse`, or an
 * error of the request, takes whoever sent it to the first field to put right,
 * or to what is wrong with the rest, as far as `around` goes.
 */
export function useRefusal<E extends HTMLElement>(error: unknown = null) {
  const around = useRef<E>(null)
  const [refusals, refuse] = useReducer((n: number) => n + 1, 0)
  // Behind the update that says what is wrong.
  useEffect(() => {
    if (refusals === 0 && !error) return
    const field = around.current?.querySelector<HTMLElement>('[aria-invalid="true"]')
    field?.focus({ preventScroll: true })
    if (field instanceof HTMLInputElement) field.select()
    // In the middle, there is room for what is said under a field.
    const wrong = field ?? around.current?.querySelector('[data-problem]')
    wrong?.scrollIntoView({ block: 'center' })
  }, [refusals, error])
  return { around, refuse }
}

/** A label over a control, with a hint or what is wrong under it. */
export function Field({
  label,
  hint,
  error,
  group,
  className,
  children,
  aside,
  ...props
}: Omit<ComponentProps<'div'>, 'role'> & {
  label: ReactNode
  hint?: ReactNode
  error?: ReactNode
  /** See useFieldParts. */
  group?: boolean
  aside?: ReactNode
}) {
  const wrong = Boolean(error)
  const { Label, ...parts } = useFieldParts({
    group,
    hint: Boolean(hint) && !wrong,
    problem: wrong,
    invalid: wrong,
  })
  return (
    <div {...props} {...parts.root} className={cn('grid content-start gap-1.5', className)}>
      <div className="flex items-center justify-between gap-2">
        <Label {...parts.label} className="text-[13px] leading-none font-medium select-none">
          {label}
        </Label>
        {aside}
      </div>
      <FieldContext value={parts.control}>{children}</FieldContext>
      {error ? (
        <p {...parts.problem} className="text-xs leading-relaxed text-destructive">
          {error}
        </p>
      ) : hint ? (
        <p {...parts.hint} className="text-xs leading-relaxed text-muted-foreground">
          {hint}
        </p>
      ) : null}
    </div>
  )
}
