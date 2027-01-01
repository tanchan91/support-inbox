import { Eye, EyeOff, LoaderCircle } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { Navigate, useLocation } from 'react-router'
import { ErrorNotice } from '@/components/ErrorNotice'
import { ProductMark } from '@/components/ProductMark'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useLogin, useMe } from './useAuth'

export function LoginPage() {
  const me = useMe()
  const login = useLogin()
  const location = useLocation()
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [showPassword, setShowPassword] = useState(false)

  // Already signed in, so go back to the page the user was trying to open.
  if (me.data) {
    const state = location.state as { from?: string } | null
    return <Navigate to={state?.from ?? '/'} replace />
  }

  function handleSubmit(event: FormEvent) {
    event.preventDefault()
    login.mutate({ email, password })
  }

  return (
    <main className="flex h-dvh overflow-y-auto bg-surface px-4">
      <div className="m-auto w-full max-w-80 py-8">
        <ProductMark className="mb-4 size-10" />
        <h1 className="text-xl font-semibold">Hộp thư hỗ trợ</h1>
        <p className="mt-1 text-muted-foreground">Đăng nhập để trả lời khách hàng.</p>

        <form onSubmit={handleSubmit} className="mt-6 flex flex-col gap-4">
          <div className="flex flex-col gap-1">
            <label htmlFor="email" className="font-medium">
              Email
            </label>
            <Input
              id="email"
              type="email"
              autoComplete="username"
              autoFocus
              required
              className="h-10"
              value={email}
              onChange={(event) => setEmail(event.target.value)}
            />
          </div>
          <div className="flex flex-col gap-1">
            <label htmlFor="password" className="font-medium">
              Mật khẩu
            </label>
            <div className="relative">
              <Input
                id="password"
                type={showPassword ? 'text' : 'password'}
                autoComplete="current-password"
                required
                className="h-10 pr-11"
                value={password}
                onChange={(event) => setPassword(event.target.value)}
              />
              <Button
                variant="ghost"
                size="icon"
                className="absolute top-0 right-0 size-10"
                aria-label="Hiện mật khẩu"
                aria-pressed={showPassword}
                onClick={() => setShowPassword(!showPassword)}
              >
                {showPassword ? <EyeOff className="size-4" /> : <Eye className="size-4" />}
              </Button>
            </div>
          </div>
          {login.error && <ErrorNotice error={login.error} />}
          <Button type="submit" variant="primary" size="lg" disabled={login.isPending}>
            {login.isPending && <LoaderCircle className="size-4 animate-spin" aria-hidden="true" />}
            {login.isPending ? 'Đang đăng nhập…' : 'Đăng nhập'}
          </Button>
        </form>
      </div>
    </main>
  )
}
