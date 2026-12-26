import { Code } from '@connectrpc/connect'
import { toast } from 'sonner'

import { errorMessage, isCode } from './api'

/**
 * Says why something failed, where there is no better place for it. That the
 * session has ended is what the page to sign in again says.
 */
export function complain(err: unknown) {
  if (!isCode(err, Code.Unauthenticated)) toast.error(errorMessage(err))
}
