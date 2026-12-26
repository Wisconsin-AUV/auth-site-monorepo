import {
  ArrowLeftIcon,
  CircleStackIcon,
  ClipboardDocumentListIcon,
  Cog6ToothIcon,
  ComputerDesktopIcon,
  EnvelopeIcon,
  KeyIcon,
  Squares2X2Icon,
  TagIcon,
  TicketIcon,
  UserGroupIcon,
  UsersIcon,
} from '@heroicons/react/20/solid'
import { Avatar } from '@wisconsin-auv/ui/Avatar'
import { Dropdown, DropdownButton } from '@wisconsin-auv/ui/Dropdown'
import { Navbar, NavbarItem, NavbarSection, NavbarSpacer } from '@wisconsin-auv/ui/Navbar'
import {
  Sidebar,
  SidebarBody,
  SidebarFooter,
  SidebarHeader,
  SidebarHeading,
  SidebarItem,
  SidebarLabel,
  SidebarSection,
} from '@wisconsin-auv/ui/Sidebar'
import { SidebarLayout } from '@wisconsin-auv/ui/SidebarLayout'
import { Navigate, Outlet, useLocation } from 'react-router'
import { UserMenu } from '@/layouts/AppLayout'
import { useUser } from '@/lib/auth'

const sections = [
  {
    heading: 'People',
    items: [
      { label: 'Users', to: '/admin/users', icon: UsersIcon },
      { label: 'Invites', to: '/admin/invites', icon: TicketIcon },
      { label: 'Attributes', to: '/admin/attributes', icon: TagIcon },
      { label: 'Sessions', to: '/admin/sessions', icon: ComputerDesktopIcon },
      { label: 'Audit log', to: '/admin/audit', icon: ClipboardDocumentListIcon },
    ],
  },
  {
    heading: 'Access',
    items: [
      { label: 'Apps', to: '/admin/apps', icon: Squares2X2Icon },
      { label: 'Groups', to: '/admin/groups', icon: UserGroupIcon },
    ],
  },
  {
    heading: 'System',
    items: [
      { label: 'Emails', to: '/admin/emails', icon: EnvelopeIcon },
      { label: 'Settings', to: '/admin/settings', icon: Cog6ToothIcon },
      { label: 'Signing keys', to: '/admin/signing-keys', icon: KeyIcon },
      { label: 'Database', to: '/admin/database', icon: CircleStackIcon },
    ],
  },
]

export function AdminLayout() {
  const user = useUser()
  const { pathname } = useLocation()

  if (!user?.admin) return <Navigate to="/" replace />

  return (
    <SidebarLayout
      navbar={
        <Navbar>
          <NavbarSpacer />
          <NavbarSection>
            <Dropdown>
              <DropdownButton as={NavbarItem} aria-label="Account menu">
                <Avatar seed={user.id} />
              </DropdownButton>
              <UserMenu user={user} anchor="bottom end" />
            </Dropdown>
          </NavbarSection>
        </Navbar>
      }
      sidebar={
        <Sidebar>
          <SidebarHeader>
            <SidebarItem to="/">
              <ArrowLeftIcon data-slot="icon" />
              <SidebarLabel>Back to your apps</SidebarLabel>
            </SidebarItem>
          </SidebarHeader>
          <SidebarBody>
            {sections.map(({ heading, items }) => (
              <SidebarSection key={heading}>
                <SidebarHeading>{heading}</SidebarHeading>
                {items.map(({ label, to, icon: Icon }) => (
                  <SidebarItem key={to} to={to} current={pathname.startsWith(to)}>
                    <Icon data-slot="icon" />
                    <SidebarLabel>{label}</SidebarLabel>
                  </SidebarItem>
                ))}
              </SidebarSection>
            ))}
          </SidebarBody>
          <SidebarFooter className="max-lg:hidden">
            <Dropdown>
              <DropdownButton as={SidebarItem}>
                <span className="flex min-w-0 items-center gap-3">
                  <Avatar seed={user.id} className="size-8 shrink-0" />
                  <span className="min-w-0">
                    <span className="block truncate text-sm/5 font-medium text-zinc-950 dark:text-white">
                      {user.name}
                    </span>
                    <span className="block truncate text-xs/5 font-normal text-zinc-500 dark:text-zinc-400">
                      {user.email}
                    </span>
                  </span>
                </span>
              </DropdownButton>
              <UserMenu user={user} anchor="top start" />
            </Dropdown>
          </SidebarFooter>
        </Sidebar>
      }
    >
      <Outlet />
    </SidebarLayout>
  )
}
