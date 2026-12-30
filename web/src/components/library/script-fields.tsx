import { PlayIcon } from 'lucide-react'
import { Fragment, useId, useMemo, useState, type ChangeEvent, type ReactNode } from 'react'

import { CodeEditor, type LineDiagnostic } from '@/components/code-editor'
import { Button } from '@/components/ui/button'
import { Field, PROBLEM } from '@/components/ui/field'
import { Input, SecretInput } from '@/components/ui/input'
import { Select, Tooltip } from '@/components/ui/menu'
import { DocsLink } from '@/components/ui/misc'
import { composing } from '@/lib/keys'
import { REPOSITORY } from '@/lib/system'
import type { ScriptRun, Variable } from '@/lib/types'
import { cn, modKey } from '@/lib/utils'

import { addressIn, EXAMPLE_OPTIONS, exampleFor, exampleIn, variablesOf } from './script'
import type { Props } from './source-fields'

const DOCS = REPOSITORY + '/blob/main/docs/config.md#脚本'

const NONE: LineDiagnostic[] = []

/** What a script asks for is secret, until someone says it is not. */
const BLANK: Variable = { value: '', secret: true }

function VariableRow({
  name,
  value,
  secret,
  onChange,
}: Variable & {
  name: string
  onChange: (to: Partial<Variable>) => void
}) {
  const id = useId()
  const field = {
    id,
    value,
    onChange: (e: ChangeEvent<HTMLInputElement>) => onChange({ value: e.target.value }),
  }
  return (
    <>
      <label htmlFor={id} className="font-mono text-[12.5px] wrap-anywhere">
        {name}
      </label>
      {secret ? (
        <SecretInput {...field} label={` ${name}`} />
      ) : (
        <Input {...field} autoComplete="off" />
      )}
      <label className="finger flex items-center gap-1.5 text-xs text-muted-foreground">
        <input
          type="checkbox"
          className="size-4 shrink-0 accent-brand"
          aria-label={`保密“${name}”`}
          checked={secret}
          onChange={(e) => onChange({ secret: e.target.checked })}
        />
        保密
      </label>
    </>
  )
}

/** The script that gets the nodes, and a field for each variable it reads. */
export function ScriptFields({
  form,
  errors: { script: problem },
  ran,
  running,
  hint,
  onRun,
  onChange,
}: Props & {
  /** What the script did the last time. */
  ran: ScriptRun | undefined
  /** It is at it, as it is written now. */
  running: boolean
  hint: ReactNode
  onRun: () => void
}) {
  const { script, variables } = form
  const example = exampleIn(script)
  // What it asked for the last time nothing was wrong with it, as it may not get that far now.
  const [asked, setAsked] = useState<string[] | null>(null)
  if (ran && !ran.error && String(ran.variables) !== String(asked)) setAsked(ran.variables)
  const { names, unused } = variablesOf(form, asked, ran?.variables)
  const setVariable = (name: string, to: Partial<Variable>) =>
    onChange({ variables: { ...variables, [name]: { ...(variables[name] ?? BLANK), ...to } } })
  const { error, line = 0 } = problem ?? {}
  const diagnostics = useMemo<LineDiagnostic[]>(
    () => (error && line ? [{ line, level: 'error', message: error }] : NONE),
    [error, line],
  )
  return (
    <>
      <Field
        group
        label="脚本"
        error={error}
        hint={hint}
        aside={
          <div className="flex flex-wrap items-center justify-end gap-x-3 gap-y-1.5">
            {example && (
              <Select
                size="sm"
                aria-label="示例"
                className="w-auto"
                value={example}
                onChange={(to) => onChange({ script: exampleFor(addressIn(script), to) })}
                options={EXAMPLE_OPTIONS}
              />
            )}
            <DocsLink href={DOCS}>编写说明</DocsLink>
            <Tooltip content="运行脚本" shortcut={`${modKey} ↵`}>
              <Button size="sm" variant="outline" pending={running} onClick={onRun}>
                <PlayIcon />
                运行
              </Button>
            </Tooltip>
          </div>
        }
      >
        <div
          {...(error && PROBLEM)}
          className={cn(
            'h-[clamp(18rem,46dvh,36rem)] min-w-0 overflow-hidden rounded-lg border',
            error && 'border-destructive',
          )}
          onKeyDown={(e) => {
            // It is about the script here, not about the whole form.
            if (e.key !== 'Enter' || !(e.ctrlKey || e.metaKey) || composing(e)) return
            e.preventDefault()
            if (!running) onRun()
          }}
        >
          <CodeEditor
            label="脚本"
            language="javascript"
            value={script}
            onChange={(script) => onChange({ script })}
            diagnostics={diagnostics}
          />
        </div>
      </Field>
      {names.length + unused.length > 0 && (
        <Field
          group
          label="变量"
          hint={
            <>
              根据脚本中的 <code className="font-mono">env.名称</code>{' '}
              自动列出，保密的变量不会显示给 Agent
            </>
          }
        >
          <div className="grid grid-cols-[fit-content(40%)_minmax(0,1fr)_auto] items-center gap-x-3 gap-y-2">
            {names.map((name) => (
              <VariableRow
                key={name}
                name={name}
                {...(variables[name] ?? BLANK)}
                onChange={(to) => setVariable(name, to)}
              />
            ))}
            {unused.map((name) => (
              <Fragment key={name}>
                <span className="font-mono text-[12.5px] wrap-anywhere text-muted-foreground">
                  {name}
                </span>
                <div className="col-span-2 flex items-center justify-between gap-2 text-xs text-muted-foreground">
                  脚本未使用
                  <Button
                    size="xs"
                    variant="ghost"
                    aria-label={`移除“${name}”`}
                    onClick={() => setVariable(name, { value: '' })}
                  >
                    移除
                  </Button>
                </div>
              </Fragment>
            ))}
          </div>
        </Field>
      )}
    </>
  )
}
