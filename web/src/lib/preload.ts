import type { FetchQueryOptions, QueryClient } from '@tanstack/react-query'

// preload is for route loaders: it waits for the page's data so the page renders complete, but
// returns cached data at once and ignores failures, leaving errors for the page to show.
export function preload(
  queryClient: QueryClient,
  // biome-ignore lint/suspicious/noExplicitAny: queries of any result type
  ...queries: FetchQueryOptions<any, any, any, any>[]
): Promise<unknown> {
  return Promise.all(queries.map((q) => queryClient.ensureQueryData(q).catch(() => undefined)))
}
