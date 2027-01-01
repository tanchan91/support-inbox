import { ChevronsUpDown, Keyboard, LogOut } from 'lucide-react'
import { useRef } from 'react'
import { Avatar } from '@/components/ui/avatar'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { useLogout, useMe } from '@/features/auth/useAuth'
import { THEME_OPTIONS, useTheme, type Theme } from '@/hooks/theme'
import { cn } from '@/lib/cn'

export function AccountMenu({ compact, onOpenShortcuts }: { compact: boolean; onOpenShortcuts: () => void }) {
  const user = useMe().data
  const logout = useLogout()
  const { theme, setTheme } = useTheme()
  const triggerRef = useRef<HTMLButtonElement>(null)
  if (!user) return null

  function openShortcuts() {
    // The menu item is about to disappear, so move focus to the account button for the dialog to return focus to.
    triggerRef.current?.focus()
    onOpenShortcuts()
  }

  return (
    // modal={false}: opening the dialog from the menu does not lock the mouse.
    <DropdownMenu modal={false}>
      <DropdownMenuTrigger
        ref={triggerRef}
        className={cn(
          'flex w-full items-center gap-2 rounded-md p-1 text-left hover:bg-accent data-[state=open]:bg-accent',
          compact && 'justify-center',
        )}
      >
        <Avatar name={user.name} />
        {/* Named by its content: an aria-label would have to repeat the avatar initials too (WCAG 2.5.3). */}
        <span className="sr-only">Tài khoản {compact && user.name}</span>{' '}
        {!compact && (
          <>
            <span className="min-w-0 flex-1">
              <span className="block truncate font-medium">{user.name}</span>
              <span aria-hidden="true" className="block truncate text-xs text-muted-foreground">
                {user.email}
              </span>
            </span>
            <ChevronsUpDown className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
          </>
        )}
      </DropdownMenuTrigger>
      <DropdownMenuContent side="top" align="start">
        <div className="px-2 py-1 wrap-anywhere">
          <p className="font-medium">{user.name}</p>
          <p className="text-xs text-muted-foreground">{user.email}</p>
        </div>
        <DropdownMenuSeparator />
        <p className="px-2 py-1 text-xs font-semibold text-muted-foreground">Giao diện</p>
        <DropdownMenuRadioGroup value={theme} onValueChange={(value) => setTheme(value as Theme)}>
          {THEME_OPTIONS.map((option) => (
            <DropdownMenuRadioItem key={option.value} value={option.value}>
              {option.label}
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
        <DropdownMenuSeparator />
        <DropdownMenuItem onSelect={openShortcuts}>
          <Keyboard className="size-4" aria-hidden="true" />
          Phím tắt
        </DropdownMenuItem>
        <DropdownMenuItem disabled={logout.isPending} onSelect={() => logout.mutate()}>
          <LogOut className="size-4" aria-hidden="true" />
          Đăng xuất
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
