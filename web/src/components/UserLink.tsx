import { Avatar } from '@wisconsin-auv/ui/Avatar'
import { clsx } from 'clsx'
import { Link } from 'react-router'

// UserLink is how the admin panel shows a person, so they can always be opened.
// With an email it's two lines, for a row about them. fallback is for when
// nobody did something, or their account was deleted.
export function UserLink({
  user,
  email,
  disabled = false,
  badges,
  fallback = '—',
}: {
  user?: { id: string; name: string }
  email?: string
  disabled?: boolean
  badges?: React.ReactNode
  fallback?: string
}) {
  if (!user) return <span className="text-zinc-500 dark:text-zinc-400">{fallback}</span>
  const large = email !== undefined
  return (
    <Link
      to={`/admin/users/${user.id}`}
      className={clsx('group flex w-fit max-w-full items-center', large ? 'gap-3' : 'gap-2')}
    >
      <Avatar
        seed={user.id}
        className={clsx('shrink-0', large ? 'size-8' : 'size-6', disabled && 'grayscale')}
      />
      <span className="min-w-0">
        <span className="flex items-center gap-2 font-medium text-zinc-950 group-hover:underline dark:text-white">
          {user.name}
          {badges}
        </span>
        {large && <span className="block truncate text-zinc-500 dark:text-zinc-400">{email}</span>}
      </span>
    </Link>
  )
}
