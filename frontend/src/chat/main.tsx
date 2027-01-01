import '@fontsource/be-vietnam-pro/400.css'
import '@fontsource/be-vietnam-pro/500.css'
import '@fontsource/be-vietnam-pro/600.css'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { shouldRetry } from '@/api/request'
import { ThemeProvider } from '@/hooks/ThemeProvider'
import '@/index.css'
import { ChatApp } from './ChatApp'

const queryClient = new QueryClient({ defaultOptions: { queries: { retry: shouldRetry } } })

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <ThemeProvider>
        <div className="flex h-dvh flex-col">
          <ChatApp />
        </div>
      </ThemeProvider>
    </QueryClientProvider>
  </StrictMode>,
)
