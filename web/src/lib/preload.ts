import type { FetchQueryOptions, QueryClient } from '@tanstack/react-query'
import { notFound } from '@tanstack/react-router'
import { isApiError } from './api'

// preload is for route loaders: it waits for the page's data so the page renders complete, but
// returns cached data at once and ignores failures, leaving errors for the page to show.
export function preload(
  queryClient: QueryClient,
  // biome-ignore lint/suspicious/noExplicitAny: queries of any result type
  ...queries: FetchQueryOptions<any, any, any, any>[]
): Promise<unknown> {
  return Promise.all(queries.map((q) => queryClient.ensureQueryData(q).catch(() => undefined)))
}

// ensureFound is for route loaders: it waits for the data a page cannot do without, and shows the
// not-found screen when the server has no such thing.
export async function ensureFound<T>(
  queryClient: QueryClient,
  // biome-ignore lint/suspicious/noExplicitAny: queries of any result type
  query: FetchQueryOptions<T, any, T, any>,
): Promise<T> {
  try {
    return await queryClient.ensureQueryData(query)
  } catch (err) {
    if (isApiError(err, 'not_found')) throw notFound()
    throw err
  }
}
