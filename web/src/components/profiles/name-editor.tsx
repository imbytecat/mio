import { useEffect, useId, useRef, useState } from 'react'

import { Input } from '@/components/ui/input'
import { composing } from '@/lib/keys'
import { NAME_LENGTH } from '@/lib/utils'

/** What is wrong with the name another profile has. */
export const NAME_TAKEN = '已有同名的配置'

/** Gives a profile another name, in the place of the one it has. */
export function NameEditor({
  initial,
  taken,
  onSave,
  onCancel,
}: {
  initial: string
  /** The names of the other profiles. */
  taken: string[]
  onSave: (name: string) => void
  onCancel: () => void
}) {
  const [value, setValue] = useState(initial)
  const [refused, setRefused] = useState(false)
  const problem = useId()
  const ref = useRef<HTMLInputElement>(null)
  useEffect(() => ref.current?.select(), [])
  const finish = () => {
    const name = value.trim()
    if (!name || name === initial) onCancel()
    else if (taken.includes(name)) setRefused(true)
    else onSave(name)
  }
  return (
    <div className="grid max-w-64 gap-1">
      <Input
        ref={ref}
        autoFocus
        value={value}
        maxLength={NAME_LENGTH}
        onChange={(e) => {
          setValue(e.target.value)
          setRefused(false)
        }}
        onBlur={finish}
        onKeyDown={(e) => {
          if (composing(e)) return
          if (e.key === 'Enter') {
            e.preventDefault()
            finish()
          }
          if (e.key === 'Escape') {
            e.preventDefault()
            onCancel()
          }
        }}
        className="h-7"
        aria-label="配置名称"
        aria-invalid={refused || undefined}
        aria-describedby={refused ? problem : undefined}
      />
      {refused && (
        <p id={problem} className="text-xs text-destructive">
          {NAME_TAKEN}
        </p>
      )}
    </div>
  )
}
