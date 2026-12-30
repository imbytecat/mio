import { XIcon } from 'lucide-react'
import { Dialog as D } from 'radix-ui'
import {
  createContext,
  Fragment,
  use,
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ComponentProps,
  type ReactNode,
  type RefObject,
} from 'react'

import { cn } from '@/lib/utils'

import { Button } from './button'
import { ErrorBoundary } from './error-boundary'
import { FieldContext } from './field'
import { giveBack, openerNow } from './focus'

/** Whether a dialog has to stay as it is for now, and what makes it so until that is called. */
const Holding = createContext<{ held: boolean; hold: () => () => void }>({
  held: false,
  hold: () => () => {},
})

export function Dialog({ children, ...props }: ComponentProps<typeof D.Root>) {
  const [holds, setHolds] = useState(0)
  const hold = useCallback(() => {
    setHolds((n) => n + 1)
    return () => setHolds((n) => n - 1)
  }, [])
  const holding = useMemo(() => ({ held: holds > 0, hold }), [holds, hold])
  return (
    <D.Root {...props}>
      <Holding value={holding}>{children}</Holding>
    </D.Root>
  )
}

/**
 * Keeps the dialog around open while something is underway in it: it is where
 * what became of that is said, and goes on from there.
 */
export function useHold(underway: boolean) {
  const { hold } = use(Holding)
  useEffect(() => (underway ? hold() : undefined), [hold, underway])
}

/** How long a dialog takes to go away. */
const CLOSING = 300

/** Whether a dialog takes the place of another one, and is there without coming in. */
const Follows = createContext(false)

/**
 * A dialog about something, open for as long as there is something. It goes
 * on showing it while it closes, and starts anew for something else. So what
 * may change meanwhile, as an answer of the server does, goes by its name.
 */
export function DialogFor<T>({
  value,
  onClose,
  children,
}: {
  value: T | null
  onClose: () => void
  children: (value: T) => ReactNode
}) {
  const open = value !== null
  const [shown, setShown] = useState({ value, open, times: 0, follows: false })
  if (open && (!shown.open || shown.value !== value))
    setShown({ value, open, times: shown.times + 1, follows: shown.open })
  else if (!open && shown.open) setShown({ ...shown, open })

  const gone = !open && shown.value !== null
  useEffect(() => {
    if (!gone) return
    const timer = setTimeout(() => setShown((s) => (s.open ? s : { ...s, value: null })), CLOSING)
    return () => clearTimeout(timer)
  }, [gone])
  return (
    <Dialog open={open} onOpenChange={(open) => !open && onClose()}>
      <Follows value={shown.follows}>
        {shown.value !== null && <Fragment key={shown.times}>{children(shown.value)}</Fragment>}
      </Follows>
    </Dialog>
  )
}

/**
 * Where the focus goes when a dialog opens and closes: to the dialog, unless a
 * field in it asked for it, so that typing never replaces what one was filled
 * in with; and back to what opened it.
 */
function useFocus() {
  const opener = useRef<HTMLElement | null>(null)
  const onOpenAutoFocus = (e: Event) => {
    if (!(e.currentTarget instanceof HTMLElement)) return
    e.preventDefault()
    e.currentTarget.focus()
  }
  const onCloseAutoFocus = (e: Event) => giveBack(e, opener.current)
  return { opener, focus: { onOpenAutoFocus, onCloseAutoFocus } }
}

/** What is written in: text in an editor, and the search in it. */
const WRITING = '.cm-content[contenteditable="true"], .cm-panels'

/**
 * Escape empties the search field it is pressed in, before it closes anything. In an editor it
 * closes the search, or has Tab leave the editor.
 */
const takesEscape = ({ target }: Event) =>
  target instanceof HTMLInputElement && target.matches('[data-search]')
    ? target.value !== ''
    : target instanceof Element && target.closest(WRITING) !== null

/** Toasts are on top of dialogs, with buttons of their own. */
const isOnToast = ({ target }: Event) =>
  target instanceof Element && target.closest('[data-sonner-toast]') !== null

const stay = (e: Event) => e.preventDefault()

type Content = ComponentProps<typeof D.Content>

/** What keys and clicks beside it do to a dialog. Nothing closes it that has to stay. */
function useClosing(
  locked: boolean,
  { onEscapeKeyDown, onPointerDownOutside }: Content,
): Partial<Content> {
  const stays = use(Holding).held || locked
  return {
    onEscapeKeyDown: (e) => {
      if (stays || takesEscape(e)) stay(e)
      else onEscapeKeyDown?.(e)
    },
    onPointerDownOutside: (e) => {
      if (stays || isOnToast(e)) stay(e)
      else onPointerDownOutside?.(e)
    },
    ...(stays && { onInteractOutside: stay }),
  }
}

/** What fails in a dialog leaves the page behind it as it is. */
function Contents({
  opener,
  children,
}: {
  opener: RefObject<HTMLElement | null>
  children: ReactNode
}) {
  // Looked up before anything in the dialog takes the focus.
  const [from] = useState(openerNow)
  useLayoutEffect(() => {
    opener.current = from
  }, [opener, from])
  return (
    <ErrorBoundary
      fallback={(message, retry) => (
        <div className="grid gap-4 p-5">
          <DialogHeader>
            <DialogTitle>内容无法显示</DialogTitle>
            <DialogDescription>已保存的内容不受影响，可重试或返回。</DialogDescription>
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
      {/* A field the dialog opens from is not one of its own. */}
      <FieldContext value={null}>{children}</FieldContext>
    </ErrorBoundary>
  )
}

/** For what is there at once. */
const STILL = 'data-[state=open]:animate-none'

/** What covers the page behind a dialog. */
export const overlay =
  'fixed inset-0 z-50 bg-black/25 backdrop-blur-[2px] data-[state=closed]:animate-out dark:bg-black/50 data-[state=closed]:fade-out-0 data-[state=open]:animate-in data-[state=open]:fade-in-0'

/** A dialog in the middle of it. */
export const centered =
  'fixed top-[50%] left-[50%] z-50 grid max-h-[calc(100dvh-2rem)] grid-cols-1 w-[calc(100%-2rem)] max-w-lg translate-x-[-50%] translate-y-[-50%] gap-4 overflow-y-auto rounded-xl bg-popover p-5 text-popover-foreground shadow-popover outline-none duration-150 data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=closed]:zoom-out-95 data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-95'

function CloseButton() {
  return (
    <D.Close
      disabled={use(Holding).held}
      className="absolute top-4 right-4 rounded-md p-1 text-muted-foreground opacity-70 transition hover:bg-accent hover:opacity-100 focus-visible:ring-2 focus-visible:ring-ring/40 focus-visible:outline-none disabled:pointer-events-none disabled:opacity-30"
    >
      <XIcon className="size-4" />
      <span className="sr-only">关闭</span>
    </D.Close>
  )
}

/** Closes the dialog it is in without doing anything. */
export function Cancel() {
  return (
    <D.Close asChild>
      <Button variant="outline" disabled={use(Holding).held}>
        取消
      </Button>
    </D.Close>
  )
}

export function DialogContent({
  className,
  children,
  closeButton = true,
  locked = false,
  ...props
}: Content & {
  closeButton?: boolean
  /** Closes by nothing but what it does itself. */
  locked?: boolean
}) {
  const { opener, focus } = useFocus()
  const closing = useClosing(locked, props)
  const still = use(Follows) && STILL
  return (
    <D.Portal>
      <D.Overlay className={cn(overlay, still)} />
      <D.Content className={cn(centered, still, className)} {...focus} {...props} {...closing}>
        <Contents opener={opener}>{children}</Contents>
        {closeButton && !locked && <CloseButton />}
      </D.Content>
    </D.Portal>
  )
}

/** A panel sliding in from the right, for editing one thing next to the list. */
export function SheetContent({ className, children, ...props }: Content) {
  const { opener, focus } = useFocus()
  const closing = useClosing(false, props)
  const still = use(Follows) && STILL
  return (
    <D.Portal>
      <D.Overlay
        className={cn(overlay, 'bg-black/15 backdrop-blur-none dark:bg-black/40', still)}
      />
      <D.Content
        className={cn(
          'fixed inset-y-0 right-0 z-50 flex h-full w-full max-w-xl flex-col bg-popover text-popover-foreground shadow-popover transition-[max-width] outline-none sm:inset-y-2 sm:right-2 sm:h-auto sm:rounded-xl duration-200 data-[state=closed]:animate-out data-[state=closed]:slide-out-to-right data-[state=open]:animate-in data-[state=open]:slide-in-from-right',
          still,
          className,
        )}
        {...focus}
        {...props}
        {...closing}
      >
        <Contents opener={opener}>{children}</Contents>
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
  aside,
  children,
  footer,
  bodyClassName,
}: {
  title: ReactNode
  description?: ReactNode
  /** A choice that all of the body depends on. It stays in its place whatever that has the sheet be like. */
  aside?: ReactNode
  children: ReactNode
  footer?: ReactNode
  bodyClassName?: string
}) {
  return (
    <>
      <div className="flex items-start justify-between gap-3 border-b px-5 py-4 pr-12">
        <div className="min-w-0">
          <D.Title className="text-base font-semibold wrap-anywhere">{title}</D.Title>
          {description && (
            <D.Description className="mt-1 text-sm text-muted-foreground">
              {description}
            </D.Description>
          )}
        </div>
        {aside && <div className="-my-1 flex shrink-0">{aside}</div>}
      </div>
      <div className={cn('flex-1 overflow-y-auto px-5 py-4', bodyClassName)}>{children}</div>
      {footer && <div className="flex justify-end gap-2 border-t px-5 py-3">{footer}</div>}
    </>
  )
}
