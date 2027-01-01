import { MutationCache, QueryCache, QueryClient, type DefaultOptions } from '@tanstack/react-query'
import { ApiError } from './client'

export const ME_KEY = ['me'] as const

// Clear the user and all cached data; ProtectedRoute will redirect to /login by itself.
export function endSession(queryClient: QueryClient) {
  queryClient.setQueryData(ME_KEY, null)
  queryClient.removeQueries({ predicate: (query) => query.queryKey[0] !== ME_KEY[0] })
}

export function createQueryClient(defaultOptions?: DefaultOptions): QueryClient {
  function handleError(error: Error) {
    // invalid_credentials means a wrong password on the login form, not an expired session.
    if (error instanceof ApiError && error.status === 401 && error.code !== 'invalid_credentials') {
      endSession(queryClient)
    }
  }

  const queryClient: QueryClient = new QueryClient({
    queryCache: new QueryCache({ onError: handleError }),
    mutationCache: new MutationCache({ onError: handleError }),
    defaultOptions: defaultOptions ?? {
      queries: {
        // Retrying a 4xx error is pointless too.
        retry: (failureCount, error) => {
          const isClientError = error instanceof ApiError && error.status >= 400 && error.status < 500
          return !isClientError && failureCount < 2
        },
      },
    },
  })
  return queryClient
}
