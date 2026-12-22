import { useMutation } from '@connectrpc/connect-query'
import {
  ArrowRightStartOnRectangleIcon,
  ShieldCheckIcon,
  Squares2X2Icon,
  UserCircleIcon,
} from '@heroicons/react/20/solid'
import { Outlet } from 'react-router'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { Avatar } from '@/components/ui/Avatar'
import {
  Dropdown,
  DropdownButton,
  DropdownDivider,
  DropdownHeader,
  DropdownItem,
  DropdownLabel,
  DropdownMenu,
} from '@/components/ui/Dropdown'
import { FlashMessageRender } from '@/components/ui/FlashMessageRender'
import {
  Navbar,
  NavbarItem,
  NavbarLabel,
  NavbarSection,
  NavbarSpacer,
} from '@/components/ui/Navbar'
import ProgressBar from '@/components/ui/ProgressBar'
import { StackedLayout } from '@/components/ui/StackedLayout'
import { AuthService } from '@/gen/wisconsinauv/auth/v1/auth_pb'
import type { User } from '@/gen/wisconsinauv/auth/v1/user_pb'
import { useSession, useUser } from '@/lib/auth'
import { flash } from '@/lib/flash'
import { leaveTo } from '@/lib/leave'
import { queryClient } from '@/lib/queryClient'

export function UserMenu({ user, anchor }: { user: User; anchor: 'bottom end' | 'top start' }) {
  const authUrl = useSession().data?.authUrl ?? ''
  const logout = useMutation(AuthService.method.logout, {
    onSuccess: () => {
      queryClient.clear()
      leaveTo(`${authUrl}/signed-out`)
    },
    onError: (err) => flash.error('Could not sign out', err),
  })

  return (
    <DropdownMenu className="min-w-56" anchor={anchor}>
      <DropdownHeader>
        <div className="text-sm/5 font-medium text-zinc-950 dark:text-white">{user.name}</div>
        <div className="text-xs/5 text-zinc-500 dark:text-zinc-400">@{user.username}</div>
      </DropdownHeader>
      <DropdownDivider />
      <DropdownItem to="/">
        <Squares2X2Icon data-slot="icon" />
        <DropdownLabel>Your apps</DropdownLabel>
      </DropdownItem>
      <DropdownItem to="/account">
        <UserCircleIcon data-slot="icon" />
        <DropdownLabel>Account</DropdownLabel>
      </DropdownItem>
      {user.admin && (
        <DropdownItem to="/admin">
          <ShieldCheckIcon data-slot="icon" />
          <DropdownLabel>Admin</DropdownLabel>
        </DropdownItem>
      )}
      <DropdownItem onClick={() => logout.mutate({})} disabled={logout.isPending}>
        <ArrowRightStartOnRectangleIcon data-slot="icon" />
        <DropdownLabel>Sign out</DropdownLabel>
      </DropdownItem>
    </DropdownMenu>
  )
}

// Toasts, the progress bar, and the password prompt live above every layout so they survive moving
// between the account page and the admin panel.
export function AppChrome() {
  return (
    <>
      <ProgressBar />
      <FlashMessageRender />
      <ConfirmDialog />
      <Outlet />
    </>
  )
}

export function AppLayout() {
  const user = useUser()

  return (
    <StackedLayout
      navbar={
        <Navbar>
          <NavbarItem to="/" current={false}>
            <NavbarLabel className="font-semibold">Wisconsin AUV Auth</NavbarLabel>
          </NavbarItem>
          <NavbarSpacer />
          <NavbarSection>
            {user?.admin && (
              <NavbarItem to="/admin" current={false} aria-label="Admin">
                <ShieldCheckIcon data-slot="icon" />
              </NavbarItem>
            )}
            {user && (
              <Dropdown>
                <DropdownButton as={NavbarItem} aria-label="Account menu">
                  <Avatar seed={user.id} />
                </DropdownButton>
                <UserMenu user={user} anchor="bottom end" />
              </Dropdown>
            )}
          </NavbarSection>
        </Navbar>
      }
    >
      <Outlet />
    </StackedLayout>
  )
}
