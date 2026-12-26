import { AlertDialog as A } from 'radix-ui'
import type { ReactNode } from 'react'
import { create } from 'zustand'

import { cn } from '@/lib/utils'

import { Button } from './button'
import { centered, overlay } from './dialog'
import { giveBack, openerNow } from './focus'

interface Question {
  title: string
  description: ReactNode
  confirm: string
  cancel?: string
  destructive?: boolean
}

interface Asked {
  open: boolean
  /** It stays when it was answered, as the dialog fades out with it. */
  question?: Question
  /** What had the focus when it was asked. */
  opener: HTMLElement | null
  answer: (ok: boolean) => void
}

const useConfirm = create<Asked>(() => ({ open: false, opener: null, answer: () => {} }))

/** Asks for confirmation; resolves true when confirmed. */
export function confirm(question: Question): Promise<boolean> {
  // One that is still open is taken for denied.
  useConfirm.getState().answer(false)
  return new Promise((resolve) => {
    const answer = (ok: boolean) => {
      useConfirm.setState({ open: false })
      resolve(ok)
    }
    useConfirm.setState({ question, opener: openerNow(), open: true, answer })
  })
}

/** Asks before what was typed is lost; resolves true when it may be. */
export const confirmLeave = () =>
  confirm({
    title: '放弃未保存的修改？',
    description: '关闭后，刚才填写的内容会丢失。',
    confirm: '放弃修改',
    cancel: '继续编辑',
    destructive: true,
  })

/**
 * For a dialog that has something typed into it: a key or a click beside it
 * asks before that is lost. Its own buttons mean what they say.
 */
export function guarded(unsaved: () => boolean, close: () => void) {
  const ask = (e: Event) => {
    if (!unsaved()) return
    e.preventDefault()
    void confirmLeave().then((ok) => ok && close())
  }
  return { onEscapeKeyDown: ask, onPointerDownOutside: ask }
}

export function ConfirmHost() {
  const { question, opener, open, answer } = useConfirm()
  return (
    <A.Root open={open} onOpenChange={(next) => !next && answer(false)}>
      <A.Portal>
        <A.Overlay className={overlay} />
        <A.Content
          className={cn(centered, 'max-w-md')}
          onCloseAutoFocus={(e) => giveBack(e, opener)}
        >
          <div className="grid gap-1.5">
            <A.Title className="text-base font-semibold">{question?.title}</A.Title>
            <A.Description asChild>
              <div className="text-sm leading-relaxed text-muted-foreground">
                {question?.description}
              </div>
            </A.Description>
          </div>
          <div className="flex justify-end gap-2">
            <A.Cancel asChild>
              <Button variant="outline">{question?.cancel ?? '取消'}</Button>
            </A.Cancel>
            <A.Action asChild>
              <Button
                variant={question?.destructive ? 'destructive' : 'default'}
                onClick={() => answer(true)}
              >
                {question?.confirm}
              </Button>
            </A.Action>
          </div>
        </A.Content>
      </A.Portal>
    </A.Root>
  )
}
