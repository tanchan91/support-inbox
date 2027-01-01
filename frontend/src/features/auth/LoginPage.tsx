import { useState, type FormEvent } from 'react'
import { Navigate, useLocation } from 'react-router'
import { ErrorNotice } from '../ErrorNotice'
import { useLogin, useMe } from './useAuth'

export function LoginPage() {
  const me = useMe()
  const login = useLogin()
  const location = useLocation()
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')

  // Đã đăng nhập thì quay lại trang đang định vào.
  if (me.data) {
    const state = location.state as { from?: string } | null
    return <Navigate to={state?.from ?? '/'} replace />
  }

  function handleSubmit(event: FormEvent) {
    event.preventDefault()
    login.mutate({ email, password })
  }

  return (
    <main className="login">
      <form onSubmit={handleSubmit}>
        <h1>Hộp thư hỗ trợ</h1>
        <label htmlFor="email">Email</label>
        <input
          id="email"
          type="email"
          autoComplete="username"
          required
          value={email}
          onChange={(event) => setEmail(event.target.value)}
        />
        <label htmlFor="password">Mật khẩu</label>
        <input
          id="password"
          type="password"
          autoComplete="current-password"
          required
          value={password}
          onChange={(event) => setPassword(event.target.value)}
        />
        {login.error && <ErrorNotice error={login.error} />}
        <button type="submit" className="primary" disabled={login.isPending}>
          {login.isPending ? 'Đang đăng nhập…' : 'Đăng nhập'}
        </button>
      </form>
    </main>
  )
}
