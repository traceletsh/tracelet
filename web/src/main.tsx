import { MutationCache, QueryCache, QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createRouter, RouterProvider } from '@tanstack/react-router'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { NotFound, RouteError } from './components/route-status'
import { isApiError } from './lib/api'
import { meQuery } from './lib/auth'
import { watchTheme } from './lib/theme'
import { routeTree } from './routeTree.gen'
import './index.css'

// A request that fails with "unauthorized" means the session ended (logout elsewhere, expiry,
// password reset). Forget the user and send them to the login page.
function onError(err: unknown) {
  if (!isApiError(err, 'unauthorized')) return
  queryClient.setQueryData(meQuery.queryKey, null)
  const here = router.state.location.href
  if (!here.startsWith('/login')) void router.navigate({ to: '/login', search: { redirect: here } })
}

const queryClient = new QueryClient({
  queryCache: new QueryCache({ onError }),
  mutationCache: new MutationCache({ onError }),
  defaultOptions: {
    queries: {
      // Route loaders fetch a page's data just before it renders; this keeps the page from
      // fetching it again right away.
      staleTime: 10_000,
      retry: (failureCount, err) => !isApiError(err) && failureCount < 2,
    },
  },
})

const router = createRouter({
  routeTree,
  context: { queryClient },
  defaultPreload: 'intent',
  // React Query decides when data is stale, so loaders always run and use its cache.
  defaultPreloadStaleTime: 0,
  scrollRestoration: true,
  defaultErrorComponent: RouteError,
  defaultNotFoundComponent: NotFound,
})

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router
  }
}

watchTheme()

const root = document.getElementById('root')
if (!root) throw new Error('missing #root element')

createRoot(root).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  </StrictMode>,
)
