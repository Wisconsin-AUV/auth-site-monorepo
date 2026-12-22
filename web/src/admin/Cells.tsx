import { clsx } from 'clsx'
import { Link } from 'react-router'
import { AppIcon } from '@/components/AppIcon'
import { Avatar } from '@/components/ui/Avatar'
import { Badge } from '@/components/ui/Badge'
import type { Access, AppSummary, Role } from '@/gen/wisconsinauv/auth/v1/access_pb'
import type { Profile } from '@/gen/wisconsinauv/auth/v1/user_pb'
import { describeAccess } from '@/lib/access'

export function PersonLink({
  id,
  name,
  email,
  disabled = false,
  badges,
}: {
  id: string
  name: string
  email: string
  disabled?: boolean
  badges?: React.ReactNode
}) {
  return (
    <Link to={`/admin/users/${id}`} className="group flex items-center gap-3">
      <Avatar seed={id} className={disabled ? 'size-8 grayscale' : 'size-8'} />
      <div className="min-w-0">
        <div className="flex items-center gap-2 font-medium text-zinc-950 group-hover:underline dark:text-white">
          {name}
          {badges}
        </div>
        <div className="truncate text-zinc-500 dark:text-zinc-400">{email}</div>
      </div>
    </Link>
  )
}

// A smaller PersonLink, for who did something rather than who a row is about.
export function ProfileLink({ profile, className }: { profile: Profile; className?: string }) {
  return (
    <Link
      to={`/admin/users/${profile.id}`}
      className={clsx(className, 'group flex w-fit items-center gap-2')}
    >
      <Avatar seed={profile.id} className="size-6" />
      <span className="text-zinc-950 group-hover:underline dark:text-white">{profile.name}</span>
    </Link>
  )
}

export function AppLink({ app }: { app: AppSummary }) {
  return (
    <Link to={`/admin/apps/${app.id}`} className="group flex items-center gap-3">
      <AppIcon app={app} />
      <span className="flex items-center gap-2 font-medium text-zinc-950 group-hover:underline dark:text-white">
        {app.name}
        {app.internal && <Badge color="sky">This site</Badge>}
      </span>
    </Link>
  )
}

export function RemovedBadge({ children = 'Removed' }: { children?: React.ReactNode }) {
  return (
    <Badge color="amber" title="The app no longer has this role. People who have it keep it.">
      {children}
    </Badge>
  )
}

// What a group gives in an app.
export function RoleName({ role }: { role?: Role }) {
  if (!role) return <span className="text-zinc-500 dark:text-zinc-400">No role</span>
  return (
    <span className="flex items-center gap-2 text-zinc-950 dark:text-white">
      {role.label}
      {role.removed && <RemovedBadge />}
    </span>
  )
}

export function AccessSummary({ access }: { access: Access }) {
  const { result, reason } = describeAccess(access)
  return (
    <>
      <div
        className={
          access.allowed
            ? 'flex items-center gap-2 text-zinc-950 dark:text-white'
            : 'text-zinc-500 dark:text-zinc-400'
        }
      >
        {result}
        {access.roles
          .filter((r) => r.removed)
          .map((r) => (
            <RemovedBadge key={r.key}>
              {access.roles.length > 1 ? `${r.label} removed` : 'Removed'}
            </RemovedBadge>
          ))}
      </div>
      {reason && (
        <div className="text-zinc-500 first-letter:uppercase dark:text-zinc-400">{reason}</div>
      )}
    </>
  )
}
