import { AlertDialog as A } from 'radix-ui'
import { useEffect, useState, type ReactNode } from 'react'
import { create } from 'zustand'

import { cn } from '@/lib/utils'

import { buttonVariants } from './button'

interface Request {
  title: ReactNode
  description?: ReactNode
  confirm?: string
  cancel?: string
  destructive?: boolean
  resolve: (ok: boolean) => void
}

const useConfirm = create<{ request: Request | null }>(() => ({ request: null }))

/** Asks for confirmation; resolves true when confirmed. */
export function confirm(opts: Omit<Request, 'resolve'>): Promise<boolean> {
  return new Promise((resolve) => {
    useConfirm.getState().request?.resolve(false)
    useConfirm.setState({ request: { ...opts, resolve } })
  })
}

export function dismissConfirmation() {
  const current = useConfirm.getState().request
  if (current) {
    current.resolve(false)
    useConfirm.setState({ request: null })
  }
}

export function ConfirmHost() {
  const request = useConfirm((s) => s.request)
  const [open, setOpen] = useState(false)
  useEffect(() => setOpen(request !== null), [request])

  const finish = (ok: boolean) => {
    request?.resolve(ok)
    setOpen(false)
    setTimeout(() => {
      if (useConfirm.getState().request === request) useConfirm.setState({ request: null })
    }, 150)
  }

  return (
    <A.Root open={open} onOpenChange={(o) => !o && finish(false)}>
      <A.Portal>
        <A.Overlay className="fixed inset-0 z-50 bg-black/25 backdrop-blur-[2px] data-[state=closed]:animate-out dark:bg-black/50 data-[state=closed]:fade-out-0 data-[state=open]:animate-in data-[state=open]:fade-in-0" />
        <A.Content className="fixed top-[50%] left-[50%] z-50 grid w-[calc(100%-2rem)] max-w-md translate-x-[-50%] translate-y-[-50%] gap-4 rounded-xl bg-popover p-5 shadow-popover duration-150 data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=closed]:zoom-out-95 data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-95">
          <div className="grid gap-1.5">
            <A.Title className="text-base font-semibold">{request?.title}</A.Title>
            <A.Description asChild>
              <div className="text-sm leading-relaxed text-muted-foreground">
                {request?.description}
              </div>
            </A.Description>
          </div>
          <div className="flex justify-end gap-2">
            <A.Cancel className={buttonVariants({ variant: 'outline' })}>
              {request?.cancel ?? '取消'}
            </A.Cancel>
            <A.Action
              className={cn(
                buttonVariants({ variant: request?.destructive ? 'destructive' : 'default' }),
              )}
              onClick={(e) => {
                e.preventDefault()
                finish(true)
              }}
            >
              {request?.confirm ?? '确定'}
            </A.Action>
          </div>
        </A.Content>
      </A.Portal>
    </A.Root>
  )
}
