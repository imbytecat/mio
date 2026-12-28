import { EyeIcon, EyeOffIcon } from 'lucide-react'
import { useId, useState, type ComponentProps } from 'react'

import { useDraft } from '@/lib/use-draft'
import { cn } from '@/lib/utils'

import { Input } from './input'

/** Why a text is not a whole number in a range, or null. Empty stands for the default. */
export function intProblem(text: string, min = 0, max = Infinity): string | null {
  if (text === '') return null
  if (!/^\d+$/.test(text)) return '请输入整数'
  if (Number(text) >= min && Number(text) <= max) return null
  return max === Infinity ? `不能小于 ${min}` : `范围 ${min}–${max}`
}

/**
 * A text field that saves on Enter or when it loses focus, never per
 * keystroke. Escape puts the saved value back. What cannot be saved stays in
 * the field, with the reason under it.
 */
export function CommitInput({
  value,
  onCommit,
  onDraft,
  validate,
  secret = false,
  mono = false,
  className,
  ...props
}: {
  value: string
  /** Gets the new text without the spaces around it. */
  onCommit: (text: string) => void
  /** Hears of what is typed, and of null when the saved value is back. */
  onDraft?: ((text: string | null) => void) | undefined
  /** Why a text cannot be saved, or null. */
  validate?: ((text: string) => string | null) | undefined
  /** Hides the text, with a button that shows it. */
  secret?: boolean | undefined
  mono?: boolean | undefined
} & Pick<
  ComponentProps<'input'>,
  'ref' | 'placeholder' | 'inputMode' | 'disabled' | 'className' | 'aria-label'
>) {
  const [shown, setShown] = useState(false)
  const reason = useId()
  const { field, refused } = useDraft(
    value,
    (typed) => {
      const text = typed.trim()
      if (text === value) return true
      if (validate?.(text)) return false
      onCommit(text)
      return true
    },
    onDraft,
  )
  const problem = refused === null ? null : validate?.(refused.trim())

  return (
    <div className="grid w-full min-w-0 gap-1">
      <div className="relative">
        <Input
          {...props}
          {...field}
          {...(problem && { 'aria-invalid': true, 'aria-describedby': reason })}
          type={secret && !shown ? 'password' : 'text'}
          // Keep password managers from filling in or saving the secret.
          autoComplete={secret ? 'new-password' : 'off'}
          data-1p-ignore={secret || undefined}
          data-lpignore={secret || undefined}
          className={cn(mono && 'font-mono text-[12.5px]', secret && 'pr-8', className)}
        />
        {secret && (
          <button
            type="button"
            onClick={() => setShown((s) => !s)}
            aria-label={shown ? '隐藏' : '显示'}
            className="absolute inset-y-0 right-0 flex w-8 items-center justify-center text-muted-foreground outline-none hover:text-foreground focus-visible:text-foreground"
          >
            {shown ? <EyeOffIcon className="size-3.5" /> : <EyeIcon className="size-3.5" />}
          </button>
        )}
      </div>
      {problem && (
        <p id={reason} className="text-xs leading-relaxed text-destructive">
          {problem}
        </p>
      )}
    </div>
  )
}
