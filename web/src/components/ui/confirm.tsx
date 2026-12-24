import { AlertDialog as A } from 'radix-ui'
import type { ReactNode } from 'react'
import { create } from 'zustand'

import { cn } from '@/lib/utils'

import { Button } from './button'
import { centered, overlay } from './dialog'

interface Question {
  title: string
  description: ReactNode
  confirm: string
  cancel?: string
  destructive?: boolean
}

/** The question stays when it was answered, as the dialog fades out with it. */
const useConfirm = create<{ question?: Question; open: boolean; answer: (ok: boolean) => void }>(
  () => ({ open: false, answer: () => {} }),
)

/** Takes a question that is open for denied. */
export const dismissConfirmation = () => useConfirm.getState().answer(false)

/** Asks for confirmation; resolves true when confirmed. */
export function confirm(question: Question): Promise<boolean> {
  dismissConfirmation()
  return new Promise((resolve) => {
    const answer = (ok: boolean) => {
      useConfirm.setState({ open: false })
      resolve(ok)
    }
    useConfirm.setState({ question, open: true, answer })
  })
}

export function ConfirmHost() {
  const { question, open, answer } = useConfirm()
  return (
    <A.Root open={open} onOpenChange={(next) => !next && answer(false)}>
      <A.Portal>
        <A.Overlay className={overlay} />
        <A.Content className={cn(centered, 'max-w-md')}>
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
