import type { ComponentProps, ReactNode } from 'react'

import { CommitInput, intProblem } from '@/components/ui/commit-input'
import { cn } from '@/lib/utils'

/** A whole number field; empty means the default. */
export function NumberInput({
  value,
  onCommit,
  unit,
  max,
  ...props
}: {
  value: number | null
  onCommit: (value: number | undefined) => void
  unit: string
  max?: number
} & Pick<ComponentProps<'input'>, 'id' | 'placeholder'>) {
  return (
    <div className="flex items-start gap-2">
      <CommitInput
        {...props}
        inputMode="numeric"
        value={value === null ? '' : String(value)}
        validate={(text) => intProblem(text, 0, max)}
        onCommit={(text) => onCommit(text === '' ? undefined : Number(text))}
      />
      <span className="shrink-0 pt-2 text-sm text-muted-foreground">{unit}</span>
    </div>
  )
}

/** A titled part of the editor, separated by a hairline. */
export function Section({
  title,
  description,
  aside,
  children,
  className,
}: {
  title: ReactNode
  description?: ReactNode
  aside?: ReactNode
  children: ReactNode
  className?: string
}) {
  return (
    <section className={cn('grid gap-4 border-t py-6 first:border-t-0 first:pt-0', className)}>
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <h2 className="text-sm font-semibold">{title}</h2>
          {description && (
            <p className="mt-0.5 text-[13px] leading-relaxed text-muted-foreground">
              {description}
            </p>
          )}
        </div>
        {aside && <div className="flex shrink-0 items-center gap-2">{aside}</div>}
      </div>
      {children}
    </section>
  )
}

/** A switch with a label and a one-line explanation. */
export function SwitchRow({
  label,
  hint,
  control,
}: {
  label: ReactNode
  hint?: ReactNode
  control: ReactNode
}) {
  return (
    <div className="flex items-start justify-between gap-4">
      <div className="min-w-0">
        <div className="text-[13px] font-medium">{label}</div>
        {hint && <p className="mt-0.5 text-xs leading-relaxed text-muted-foreground">{hint}</p>}
      </div>
      <div className="pt-0.5">{control}</div>
    </div>
  )
}
