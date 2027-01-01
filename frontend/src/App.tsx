import { Navigate, Route, Routes } from 'react-router'
import { LoginPage } from '@/features/auth/LoginPage'
import { ProtectedRoute } from '@/features/auth/ProtectedRoute'
import { InboxLayout } from '@/features/layout/InboxLayout'
import { createTicketInvalidator } from '@/features/realtime/invalidation'
import { RealtimeProvider } from '@/features/realtime/RealtimeProvider'
import { FirstResponsePage } from '@/features/reports/FirstResponsePage'
import { ConversationPage } from '@/features/tickets/ConversationPage'
import { NoSelection } from '@/features/tickets/NoSelection'
import { ThemeProvider } from '@/hooks/ThemeProvider'

export function App() {
  return (
    <ThemeProvider>
      <Routes>
        <Route path="/login" element={<LoginPage />} />
        <Route element={<ProtectedRoute />}>
          <Route
            element={
              <RealtimeProvider path="/api/ws" createHandler={createTicketInvalidator}>
                <InboxLayout />
              </RealtimeProvider>
            }
          >
            <Route index element={<NoSelection />} />
            <Route path="tickets/:ticketId" element={<ConversationPage />} />
            <Route path="reports" element={<FirstResponsePage />} />
          </Route>
        </Route>
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    </ThemeProvider>
  )
}
