import { XIcon } from 'lucide-react'
import { Dialog as D } from 'radix-ui'
import type { ComponentProps, ReactNode } from 'react'

import { ErrorBoundary } from '@/components/error-boundary'
import { cn } from '@/lib/utils'

import { Button } from './button'

export const Dialog = D.Root

/** What fails in a dialog leaves the page behind it as it is. */
function Contents({ children }: { children: ReactNode }) {
  return (
    <ErrorBoundary
      fallback={(message, retry) => (
        <div className="grid gap-4 p-5">
          <DialogHeader>
            <DialogTitle>内容无法显示</DialogTitle>
            <DialogDescription>草稿不受影响，可重试或返回。</DialogDescription>
            <p className="font-mono text-xs break-words text-muted-foreground">{message}</p>
          </DialogHeader>
          <DialogFooter>
            <D.Close asChild>
              <Button variant="outline">返回</Button>
            </D.Close>
            <Button onClick={retry}>重试</Button>
          </DialogFooter>
        </div>
      )}
    >
      {children}
    </ErrorBoundary>
  )
}

/** What covers the page behind a dialog. */
export const overlay =
  'fixed inset-0 z-50 bg-black/25 backdrop-blur-[2px] data-[state=closed]:animate-out dark:bg-black/50 data-[state=closed]:fade-out-0 data-[state=open]:animate-in data-[state=open]:fade-in-0'

/** A dialog in the middle of it. */
export const centered =
  'fixed top-[50%] left-[50%] z-50 grid max-h-[calc(100dvh-2rem)] w-[calc(100%-2rem)] max-w-lg translate-x-[-50%] translate-y-[-50%] gap-4 overflow-y-auto rounded-xl bg-popover p-5 text-popover-foreground shadow-popover outline-none duration-150 data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=closed]:zoom-out-95 data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-95'

function CloseButton() {
  return (
    <D.Close className="absolute top-4 right-4 rounded-md p-1 text-muted-foreground opacity-70 transition hover:bg-accent hover:opacity-100 focus-visible:ring-2 focus-visible:ring-ring/40 focus-visible:outline-none">
      <XIcon className="size-4" />
      <span className="sr-only">关闭</span>
    </D.Close>
  )
}

export function DialogContent({
  className,
  children,
  closeButton = true,
  ...props
}: ComponentProps<typeof D.Content> & { closeButton?: boolean }) {
  return (
    <D.Portal>
      <D.Overlay className={overlay} />
      <D.Content className={cn(centered, className)} {...props}>
        <Contents>{children}</Contents>
        {closeButton && <CloseButton />}
      </D.Content>
    </D.Portal>
  )
}

/** A panel sliding in from the right, for editing one thing next to the list. */
export function SheetContent({ className, children, ...props }: ComponentProps<typeof D.Content>) {
  return (
    <D.Portal>
      <D.Overlay className={cn(overlay, 'bg-black/15 backdrop-blur-none dark:bg-black/40')} />
      <D.Content
        className={cn(
          'fixed inset-y-0 right-0 z-50 flex h-full w-full max-w-xl flex-col bg-popover text-popover-foreground shadow-popover outline-none sm:inset-y-2 sm:right-2 sm:h-auto sm:rounded-xl duration-200 data-[state=closed]:animate-out data-[state=closed]:slide-out-to-right data-[state=open]:animate-in data-[state=open]:slide-in-from-right',
          className,
        )}
        {...props}
      >
        <Contents>{children}</Contents>
        <CloseButton />
      </D.Content>
    </D.Portal>
  )
}

export function DialogHeader({ className, ...props }: ComponentProps<'div'>) {
  return <div className={cn('grid gap-1.5 pr-6', className)} {...props} />
}

export function DialogFooter({ className, ...props }: ComponentProps<'div'>) {
  return (
    <div
      className={cn('flex flex-col-reverse gap-2 sm:flex-row sm:justify-end', className)}
      {...props}
    />
  )
}

export function DialogTitle({ className, ...props }: ComponentProps<typeof D.Title>) {
  return <D.Title className={cn('text-base leading-tight font-semibold', className)} {...props} />
}

export function DialogDescription({ className, ...props }: ComponentProps<typeof D.Description>) {
  return (
    <D.Description
      className={cn('text-sm leading-relaxed text-muted-foreground', className)}
      {...props}
    />
  )
}

/** Header, scrolling body and footer for SheetContent. */
export function SheetLayout({
  title,
  description,
  children,
  footer,
  bodyClassName,
}: {
  title: ReactNode
  description?: ReactNode
  children: ReactNode
  footer?: ReactNode
  bodyClassName?: string
}) {
  return (
    <>
      <div className="border-b px-5 py-4 pr-12">
        <D.Title className="text-base font-semibold">{title}</D.Title>
        {description ? (
          <D.Description className="mt-1 text-sm text-muted-foreground">
            {description}
          </D.Description>
        ) : (
          <D.Description className="sr-only">编辑</D.Description>
        )}
      </div>
      <div className={cn('flex-1 overflow-y-auto px-5 py-4', bodyClassName)}>{children}</div>
      {footer && <div className="flex justify-end gap-2 border-t px-5 py-3">{footer}</div>}
    </>
  )
}
