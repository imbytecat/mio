import { CheckIcon } from 'lucide-react'
import { RadioGroup as R } from 'radix-ui'

import { cn } from '@/lib/utils'

/** Cards to choose one of, where a name alone does not say enough. */
export function Choices<V extends string>({
  value,
  onChange,
  options,
  className,
  ...props
}: {
  /** Unless a field around it says what it is for. */
  'aria-label'?: string
  value: V
  onChange: (value: V) => void
  options: { value: V; label?: string; hint: string }[]
  className?: string
}) {
  return (
    <R.Root
      {...props}
      value={value}
      onValueChange={(v) => onChange(v as V)}
      className={cn('grid gap-2', className)}
    >
      {options.map((o) => (
        <R.Item
          key={o.value}
          value={o.value}
          className="group flex flex-col items-start gap-1 rounded-lg border bg-card p-3 text-left shadow-xs transition-[border-color,box-shadow] outline-none hover:border-foreground/20 focus-visible:ring-[3px] focus-visible:ring-ring/30 data-[state=checked]:border-brand/60 data-[state=checked]:ring-[3px] data-[state=checked]:ring-brand/12"
        >
          <span className="flex w-full items-center justify-between gap-2 text-sm font-medium">
            {o.label ?? o.value}
            <span className="flex size-4 shrink-0 items-center justify-center rounded-full border border-input bg-background transition-colors group-data-[state=checked]:border-brand group-data-[state=checked]:bg-brand group-data-[state=checked]:text-brand-foreground">
              <R.Indicator>
                <CheckIcon className="size-2.5" strokeWidth={3.5} />
              </R.Indicator>
            </span>
          </span>
          <span className="text-xs leading-relaxed text-pretty text-muted-foreground">
            {o.hint}
          </span>
        </R.Item>
      ))}
    </R.Root>
  )
}
