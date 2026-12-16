import { ConnectError, Code } from '@connectrpc/connect'
import { QueryClient } from '@tanstack/react-query'

export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      retry: (count, err) =>
        count < 2 &&
        (!(err instanceof ConnectError) ||
          [Code.Unavailable, Code.DeadlineExceeded, Code.Internal, Code.Unknown].includes(
            err.code,
          )),
      refetchOnWindowFocus: false,
      staleTime: 10_000,
    },
  },
})
