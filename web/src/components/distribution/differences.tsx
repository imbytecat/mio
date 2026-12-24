import { keepPreviousData, useQueries, useQuery } from '@tanstack/react-query'
import { ArrowRightIcon } from 'lucide-react'
import { Fragment } from 'react'
import { Link } from 'wouter'

import { Notice, Section } from '@/components/form/fields'
import { Button } from '@/components/ui/button'
import { Badge, Spinner } from '@/components/ui/misc'
import { errorMessage } from '@/lib/api'
import { addressOf, pageAt } from '@/lib/pages'
import { queries } from '@/lib/query'
import type { Note, Target } from '@/lib/types'
import { useDebounced } from '@/lib/use-debounced'
import { useDoc, useEditor, useSyntaxError } from '@/store/editor'

import { formatsInUse, outputOf, useTargets } from './targets'

const KINDS = [
  { kind: 'lost', title: '没有生效' },
  { kind: 'changed', title: '效果不同' },
] as const

function NoteRow({ note, onPick }: { note: Note; onPick: (note: Note) => void }) {
  return (
    <button
      type="button"
      onClick={() => onPick(note)}
      className="group flex w-full items-start gap-4 px-4 py-2.5 text-left text-[13px] leading-relaxed transition-colors outline-none hover:bg-accent/40 focus-visible:bg-accent/40"
    >
      <span className="min-w-0 flex-1">{note.message}</span>
      <span className="flex shrink-0 items-center gap-1 text-xs leading-[inherit] text-muted-foreground group-hover:text-foreground">
        {pageAt(addressOf(note.path))?.label}
        <ArrowRightIcon className="size-3.5" />
      </span>
    </button>
  )
}

/** Where the clients of a format do not do what the draft says. */
export function Differences({ target, onPick }: { target: Target; onPick: (note: Note) => void }) {
  const text = useDebounced(
    useEditor((s) => s.text),
    600,
  )
  const broken = useSyntaxError() !== null
  const output = useQuery({
    ...outputOf(target.id, text, !broken),
    placeholderData: keepPreviousData,
  })
  if (broken) return null
  const notes = output.data?.notes
  return (
    <Section
      id={`targets.${target.id}`}
      title={
        <>
          与配置的差异
          {notes && notes.length > 0 && <Badge variant="secondary">{notes.length}</Badge>}
        </>
      }
    >
      {output.error ? (
        <div className="flex items-center gap-3 px-4 py-3 text-[13px]">
          <span className="min-w-0 flex-1 text-destructive">{errorMessage(output.error)}</span>
          <Button variant="outline" size="xs" onClick={() => void output.refetch()}>
            重试
          </Button>
        </div>
      ) : !notes ? (
        <p className="flex items-center gap-2 px-4 py-3 text-[13px] text-muted-foreground">
          <Spinner />
          正在比较…
        </p>
      ) : notes.length === 0 ? (
        <p className="px-4 py-3 text-[13px] text-muted-foreground">
          没有差异，{target.name} 会完整按照这份配置工作。
        </p>
      ) : (
        KINDS.map(({ kind, title }) => {
          const list = notes.filter((n) => n.kind === kind)
          return (
            list.length > 0 && (
              <div key={kind}>
                <h4 className="bg-muted/40 px-4 py-1.5 text-xs text-muted-foreground">{title}</h4>
                {list.map((note, i) => (
                  <NoteRow key={i} note={note} onPick={onPick} />
                ))}
              </div>
            )
          )
        })
      )}
    </Section>
  )
}

/** Tells which of the formats the draft is for have differences. */
export function FormatDifferences({ onOpen }: { onOpen?: () => void }) {
  const doc = useDoc()
  const text = useEditor((s) => s.text)
  const profileId = useEditor((s) => s.profileId) ?? ''
  const targets = useTargets().data
  const links = useQuery(queries.links(profileId)).data
  const formats = targets && links ? formatsInUse(targets, doc, links) : []
  const outputs = useQueries({ queries: formats.map((t) => outputOf(t.id, text)) })
  const found = formats.flatMap((target, i) => {
    const count = outputs[i]?.data?.notes.length ?? 0
    return count > 0 ? [{ target, count }] : []
  })
  if (found.length === 0) return null
  return (
    <Notice tone="info">
      与配置的差异：
      {found.map(({ target, count }, i) => (
        <Fragment key={target.id}>
          {i > 0 && ' · '}
          <Link
            href={`~/p/${profileId}/targets/${target.id}`}
            onClick={onOpen}
            className="underline decoration-border underline-offset-2 hover:text-foreground hover:decoration-foreground"
          >
            {target.name} {count} 处
          </Link>
        </Fragment>
      ))}
    </Notice>
  )
}
