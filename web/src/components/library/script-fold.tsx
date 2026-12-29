import { Fragment, useId, useMemo, useState, type ChangeEvent } from 'react'

import { CodeEditor, type LineDiagnostic } from '@/components/code-editor'
import { Button } from '@/components/ui/button'
import { Field, PROBLEM } from '@/components/ui/field'
import { Fold } from '@/components/ui/fold'
import { Input, SecretInput } from '@/components/ui/input'
import type { ScriptRun, Variable } from '@/lib/types'
import { cn } from '@/lib/utils'

import { scriptText } from './model'
import { DATA_EXAMPLE, PAGE_EXAMPLE, variablesOf } from './script'
import type { Props } from './source-fields'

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

/** The script that finds the nodes in what is no subscription, and a field for all it asks for. */
export function ScriptFold({
  form,
  errors: { script: problem },
  ran,
  page,
  onChange,
}: Props & {
  /** How the script did with what was downloaded, once it is there. */
  ran: ScriptRun | undefined
  /** What was downloaded is a page. */
  page: boolean
}) {
  const { script, variables } = form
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
    <Fold
      title="解析脚本"
      summary="从网页或接口数据中提取节点"
      set={scriptText(form, names)}
      forceOpen={problem !== undefined}
    >
      <Field
        group
        label="JavaScript"
        error={error}
        hint={!script.trim() && '也可由 Agent 编写'}
        aside={
          !script.trim() && (
            <Button
              size="xs"
              variant="ghost"
              className="-my-1.5 text-muted-foreground"
              onClick={() => onChange({ script: page ? PAGE_EXAMPLE : DATA_EXAMPLE })}
            >
              插入示例
            </Button>
          )
        }
      >
        <div
          {...(error && PROBLEM)}
          className={cn(
            'h-72 min-w-0 overflow-hidden rounded-lg border',
            error && 'border-destructive',
          )}
        >
          <CodeEditor
            label="解析脚本"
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
      {ran?.console && (
        <Field group label="控制台输出">
          <pre
            tabIndex={0}
            className="max-h-48 overflow-auto rounded-lg border bg-muted/40 px-3 py-2 font-mono text-xs leading-relaxed wrap-anywhere whitespace-pre-wrap outline-none focus-visible:ring-2 focus-visible:ring-ring/40"
          >
            {ran.console}
          </pre>
        </Field>
      )}
    </Fold>
  )
}
