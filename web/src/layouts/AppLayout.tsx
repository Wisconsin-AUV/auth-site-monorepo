import { useMutation } from '@connectrpc/connect-query'
import {
  ArrowRightStartOnRectangleIcon,
  ShieldCheckIcon,
  Squares2X2Icon,
  UserCircleIcon,
} from '@heroicons/react/20/solid'
import { Avatar } from '@wisconsin-auv/ui/Avatar'
import {
  Dropdown,
  DropdownButton,
  DropdownDivider,
  DropdownHeader,
  DropdownItem,
  DropdownLabel,
  DropdownMenu,
} from '@wisconsin-auv/ui/Dropdown'
import {
  Navbar,
  NavbarItem,
  NavbarLabel,
  NavbarSection,
  NavbarSpacer,
} from '@wisconsin-auv/ui/Navbar'
import { StackedLayout } from '@wisconsin-auv/ui/StackedLayout'
import { flash } from '@wisconsin-auv/ui/flash'
import { Outlet } from 'react-router'
import { AuthService } from '@/gen/wisconsinauv/auth/v1/auth_pb'
import type { User } from '@/gen/wisconsinauv/auth/v1/user_pb'
import { useSession, useUser } from '@/lib/auth'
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
