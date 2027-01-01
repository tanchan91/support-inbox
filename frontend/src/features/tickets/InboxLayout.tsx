import { Outlet, useMatch } from 'react-router'
import { ErrorNotice } from '../ErrorNotice'
import { useLogout, useMe } from '../auth/useAuth'
import { DraftsProvider } from './DraftsProvider'
import { TicketList } from './TicketList'

export function InboxLayout() {
  const me = useMe()
  const logout = useLogout()
  // Màn hình hẹp chỉ hiện một cột; CSS dựa vào class này.
  const hasSelection = useMatch('/tickets/:ticketId') !== null

  return (
    <DraftsProvider>
      <div className="app">
        <header className="topbar">
          <h1>Hộp thư hỗ trợ</h1>
          <span>{me.data?.name}</span>
          <button type="button" disabled={logout.isPending} onClick={() => logout.mutate()}>
            Đăng xuất
          </button>
        </header>
        {logout.error && <ErrorNotice error={logout.error} />}
        <div className={hasSelection ? 'panes has-selection' : 'panes'}>
          <TicketList />
          <main className="detail-pane">
            <Outlet />
          </main>
        </div>
      </div>
    </DraftsProvider>
  )
}
