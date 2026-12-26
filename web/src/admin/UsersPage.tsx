import { useQuery } from '@connectrpc/connect-query'
import { timestampDate } from '@bufbuild/protobuf/wkt'
import { MagnifyingGlassIcon } from '@heroicons/react/20/solid'
import { Badge } from '@wisconsin-auv/ui/Badge'
import { QueryError } from '@wisconsin-auv/ui/Callout'
import { Heading } from '@wisconsin-auv/ui/Heading'
import { Input, InputGroup } from '@wisconsin-auv/ui/Input'
import { PageSpinner } from '@wisconsin-auv/ui/LoadingSpinner'
import PageContentBlock from '@wisconsin-auv/ui/PageContentBlock'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@wisconsin-auv/ui/Table'
import { useDeferredValue, useState } from 'react'
import { UserLink } from '@/components/UserLink'
import { UserService, type User } from '@/gen/wisconsinauv/auth/v1/user_pb'
import { useSession, useUser } from '@/lib/auth'
import { formatRelative } from '@/lib/format'
import { formatValue, toValues, useAttributes } from './attributes'
import { UserActions } from './UserActions'

export function UserBadges({ user, self }: { user: User; self: boolean }) {
  // Unverified emails only matter when sign-up checks them with a code.
  const verifying = useSession().data?.emailVerificationRequired ?? false
  return (
    <>
      {self && <Badge color="sky">You</Badge>}
      {user.admin && <Badge color="indigo">Admin</Badge>}
      {user.disabled && <Badge color="red">Deactivated</Badge>}
      {verifying && !user.emailVerified && <Badge color="amber">Unverified</Badge>}
    </>
  )
}

export function UsersPage() {
  const me = useUser()
  const { data, isPending, error } = useQuery(UserService.method.listUsers, {})
  const [search, setSearch] = useState('')
  const query = useDeferredValue(search.trim().toLowerCase())
  const all = data?.users ?? []
  const attributes = useAttributes().data?.attributes.filter((a) => a.userCount > 0) ?? []
  const users = all.filter(
    (u) =>
      !query ||
      u.name.toLowerCase().includes(query) ||
      u.username.includes(query) ||
      u.email.includes(query) ||
      attributes.some((a) =>
        formatValue(a, toValues(u.attributes)[a.id]).toLowerCase().includes(query),
      ),
  )

  return (
    <PageContentBlock title="Users · Admin · Wisconsin AUV Auth">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <Heading>Users</Heading>
        <div className="w-full sm:max-w-xs">
          <InputGroup>
            <MagnifyingGlassIcon data-slot="icon" />
            <Input
              type="search"
              aria-label="Search users"
              placeholder="Search"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
          </InputGroup>
        </div>
      </div>

      {isPending ? (
        <PageSpinner />
      ) : error ? (
        <QueryError title="Could not load users" error={error} className="mt-8" />
      ) : (
        <Table className="mt-8 [--gutter:--spacing(6)] lg:[--gutter:--spacing(10)]">
          <TableHead>
            <TableRow>
              <TableHeader>User</TableHeader>
              <TableHeader>Username</TableHeader>
              <TableHeader>Sign-in</TableHeader>
              {attributes.map((a) => (
                <TableHeader key={a.id}>{a.label}</TableHeader>
              ))}
              <TableHeader className="text-right">Last sign-in</TableHeader>
              <TableHeader className="relative w-0">
                <span className="sr-only">Actions</span>
              </TableHeader>
            </TableRow>
          </TableHead>
          <TableBody>
            {users.map((u) => {
              const self = u.id === me?.id
              const values = toValues(u.attributes)
              return (
                <TableRow key={u.id}>
                  <TableCell>
                    <UserLink
                      user={u}
                      email={u.email}
                      disabled={u.disabled}
                      badges={<UserBadges user={u} self={self} />}
                    />
                  </TableCell>
                  <TableCell className="text-zinc-500 dark:text-zinc-400">@{u.username}</TableCell>
                  <TableCell>
                    <div className="flex flex-wrap gap-1.5">
                      {u.hasPassword && <Badge>Password</Badge>}
                      {u.slackLinked && <Badge>Slack</Badge>}
                      {u.hasPasskey && <Badge>Passkey</Badge>}
                    </div>
                  </TableCell>
                  {attributes.map((a) => (
                    <TableCell key={a.id} className="max-w-64 truncate">
                      {formatValue(a, values[a.id])}
                    </TableCell>
                  ))}
                  <TableCell className="text-right text-zinc-500 dark:text-zinc-400">
                    {u.lastLoginAt ? formatRelative(timestampDate(u.lastLoginAt)) : 'Never'}
                  </TableCell>
                  <TableCell>{!self && <UserActions user={u} />}</TableCell>
                </TableRow>
              )
            })}
          </TableBody>
        </Table>
      )}
      {!isPending && !error && users.length === 0 && query && (
        <p className="py-10 text-center text-sm/6 text-zinc-500 dark:text-zinc-400">
          No users match “{search.trim()}”
        </p>
      )}
    </PageContentBlock>
  )
}
