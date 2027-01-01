import { Navigate, Route, Routes } from 'react-router'
import { LoginPage } from './features/auth/LoginPage'
import { ProtectedRoute } from './features/auth/ProtectedRoute'
import { ConversationPage } from './features/tickets/Conversation'
import { InboxLayout } from './features/tickets/InboxLayout'

export function App() {
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      <Route element={<ProtectedRoute />}>
        <Route element={<InboxLayout />}>
          <Route index element={<p className="state">Chọn một ticket để xem hội thoại.</p>} />
          <Route path="tickets/:ticketId" element={<ConversationPage />} />
        </Route>
      </Route>
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  )
}
