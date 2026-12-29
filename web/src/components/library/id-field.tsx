import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'

/** What configs call an entry by. It always has one, so nobody has to think of any. */
export function IDField({
  value,
  usual,
  error,
  used,
  onChange,
}: {
  /** What was typed, if anything was. */
  value: string | undefined
  /** The ID it has, or gets as long as none is typed. */
  usual: string
  error: string | undefined
  /** Configs call it by the one it has. */
  used: boolean
  onChange: (id: string) => void
}) {
  const another = used && (value?.trim() || usual) !== usual
  return (
    <Field
      label="ID"
      error={error}
      hint={another ? '引用此 ID 的配置将同步修改，发布后生效' : '在 YAML 中用作键名'}
    >
      <Input
        value={value ?? usual}
        onChange={(e) => onChange(e.target.value)}
        placeholder={usual}
        className="font-mono text-[12.5px]"
        autoComplete="off"
        autoCapitalize="none"
        autoCorrect="off"
      />
    </Field>
  )
}
