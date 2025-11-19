import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { ReactQueryDevtools } from '@tanstack/react-query-devtools'

import App from './App'
import './index.css'

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      // Stale time: 30s — scores update every few minutes so short stale time is appropriate
      staleTime: 30_000,
      // Retry once on failure with 3s delay
      retry: 1,
      retryDelay: 3_000,
      // Refetch on window focus to show latest scores after tabbing back
      refetchOnWindowFocus: true,
    },
    mutations: {
      retry: 0,
    },
  },
})

const root = document.getElementById('root')
if (!root) {
  throw new Error('Root element not found — check index.html')
}

createRoot(root).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <App />
      {import.meta.env.DEV && <ReactQueryDevtools initialIsOpen={false} />}
    </QueryClientProvider>
  </StrictMode>
)
