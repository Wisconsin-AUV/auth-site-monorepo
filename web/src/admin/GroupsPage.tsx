import { timestampMs } from '@bufbuild/protobuf/wkt'
import { useQuery } from '@connectrpc/connect-query'
import { ExclamationTriangleIcon, MagnifyingGlassIcon, PlusIcon } from '@heroicons/react/20/solid'
import { UserGroupIcon } from '@heroicons/react/24/outline'
import { Avatar } from '@wisconsin-auv/ui/Avatar'
import { Badge } from '@wisconsin-auv/ui/Badge'
import { Button } from '@wisconsin-auv/ui/Button'
import { QueryError } from '@wisconsin-auv/ui/Callout'
import { Heading, Subheading } from '@wisconsin-auv/ui/Heading'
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
import { Text } from '@wisconsin-auv/ui/Text'
import { Tooltip } from '@wisconsin-auv/ui/Tooltip'
import { clsx } from 'clsx'
import { useDeferredValue, useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { AppIcon } from '@/components/AppIcon'
import { When } from '@/components/When'
import type { AppSummary, Role } from '@/gen/wisconsinauv/auth/v1/access_pb'
import {
  GroupService,
  type GroupMember,
  type GroupSummary,
} from '@/gen/wisconsinauv/auth/v1/group_pb'
import { formatNumber, plural } from '@/lib/format'
import { GroupMenu } from './GroupActions'
import { GroupDialog } from './GroupDialog'

const STACK_SIZE = 4
const NAMES_SHOWN = 10

// Positioned, or a deactivated person's grayscale would draw them over the next circle.
const circle =
  'relative size-8 rounded-full ring-2 ring-white transition-transform duration-150 hover:-translate-y-0.5 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-500 motion-reduce:transition-none dark:ring-zinc-900'

const contains = (query: string, ...texts: (string | undefined)[]) =>
  texts.some((t) => t?.toLowerCase().includes(query))

const memberMatches = (query: string, { user, email }: GroupMember) =>
  contains(query, user?.name, user?.username, email)

const groupMatches = (query: string, { group, description, members, apps }: GroupSummary) =>
  contains(query, group?.name, description) ||
  members.some((m) => memberMatches(query, m)) ||
  apps.some(({ app, role }) => contains(query, app?.name, role?.label))

function MemberStack({ groupId, members }: { groupId: string; members: GroupMember[] }) {
  // The last circle counts everyone left over, so it never stands for just one person.
  const shown = members.length > STACK_SIZE ? members.slice(0, STACK_SIZE - 1) : members
  const rest = members.slice(shown.length)
  return (
    // As wide as a full stack, which lines up the text beside it from row to row.
    <div className="flex w-26 shrink-0 -space-x-2">
      {shown.map(({ user, disabled, addedAt }) =>
        user ? (
          <Tooltip
            key={user.id}
            content={
              <>
                <div className="font-medium">{user.name}</div>
                <div className="text-zinc-500 dark:text-zinc-400">
                  {disabled && 'Deactivated · '}Added <When at={addedAt} />
                </div>
              </>
            }
          >
            <Link to={`/admin/users/${user.id}`} aria-label={user.name} className={circle}>
              <Avatar seed={user.id} className={clsx('size-full', disabled && 'grayscale')} />
            </Link>
          </Tooltip>
        ) : null,
      )}
      {rest.length > 0 && (
        <Tooltip
          content={
            <ul>
              {rest.slice(0, NAMES_SHOWN).map(({ user, disabled }) => (
                <li key={user?.id}>
                  {user?.name}
                  {disabled && (
                    <span className="text-zinc-500 dark:text-zinc-400"> · Deactivated</span>
                  )}
                </li>
              ))}
              {rest.length > NAMES_SHOWN && (
                <li className="text-zinc-500 dark:text-zinc-400">
                  and {formatNumber(rest.length - NAMES_SHOWN)} more
                </li>
              )}
            </ul>
          }
        >
          <Link
            to={`/admin/groups/${groupId}`}
            aria-label={`${formatNumber(rest.length)} more`}
            className={clsx(
              circle,
              'flex items-center justify-center bg-zinc-100 text-xs font-medium text-zinc-600 dark:bg-zinc-800 dark:text-zinc-300',
            )}
          >
            +{formatNumber(rest.length)}
          </Link>
        </Tooltip>
      )}
    </div>
  )
}

function Members({
  groupId,
  members,
  query,
}: {
  groupId: string
  members: GroupMember[]
  query: string
}) {
  if (members.length === 0) {
    return <span className="text-zinc-500 dark:text-zinc-400">Nobody yet</span>
  }
  const deactivated = members.filter((m) => m.disabled).length
  const newest = members.reduce((a, b) =>
    a.addedAt && b.addedAt && timestampMs(b.addedAt) > timestampMs(a.addedAt) ? b : a,
  )
  // Whoever the search found goes first, or the row wouldn't show why it's there.
  const found = query ? members.filter((m) => memberMatches(query, m)) : []
  const ordered = [...found, ...members.filter((m) => !found.includes(m))]
  return (
    <div className="flex items-center gap-3">
      <MemberStack groupId={groupId} members={ordered} />
      <div>
        <div className="flex items-center gap-2 text-zinc-950 dark:text-white">
          {plural(members.length, 'person', 'people')}
          {deactivated > 0 && <Badge color="red">{formatNumber(deactivated)} deactivated</Badge>}
        </div>
        <div className="text-zinc-500 dark:text-zinc-400">
          Newest joined <When at={newest.addedAt} />
        </div>
      </div>
    </div>
  )
}

function Grant({ app, role }: { app: AppSummary; role?: Role }) {
  return (
    // One width for all of them, which lines them up from row to row.
    <Tooltip
      className="w-40"
      content={
        <>
          <div className="flex items-center gap-2 font-medium">
            <AppIcon app={app} className="size-5 text-xs" />
            {role ? `${role.label} in ${app.name}` : app.name}
          </div>
          <div className="mt-1 text-zinc-500 dark:text-zinc-400">
            {!role ? (
              'Can use it, without a role'
            ) : role.permissions.length === 0 ? (
              'The app doesn’t say what this role can do'
            ) : (
              <ul className="list-disc pl-4">
                {role.permissions.map((p) => (
                  <li key={p}>{p}</li>
                ))}
              </ul>
            )}
          </div>
          {role?.removed && (
            <div className="mt-1 text-amber-700 dark:text-amber-400">
              The app no longer has this role. People who have it keep it.
            </div>
          )}
        </>
      }
    >
      <Link
        to={`/admin/apps/${app.id}`}
        className="group flex w-full items-center gap-2.5 rounded-lg focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-500"
      >
        <AppIcon app={app} />
        <span className="min-w-0">
          <span className="block truncate font-medium text-zinc-950 group-hover:underline dark:text-white">
            {app.name}
          </span>{' '}
          <span
            className={clsx(
              'flex items-center gap-1',
              role?.removed
                ? 'text-amber-700 dark:text-amber-400'
                : 'text-zinc-500 dark:text-zinc-400',
            )}
          >
            {role?.removed && <ExclamationTriangleIcon aria-hidden className="size-4 shrink-0" />}
            <span className="truncate">{role?.label ?? 'No role'}</span>
            {role?.removed && <span className="sr-only"> (removed)</span>}
          </span>
        </span>
      </Link>
    </Tooltip>
  )
}

export function GroupsPage() {
  const { data, isPending, error } = useQuery(GroupService.method.listGroups, {})
  const [creating, setCreating] = useState(false)
  const [search, setSearch] = useState('')
  const query = useDeferredValue(search.trim().toLowerCase())
  const navigate = useNavigate()
  const empty = data?.groups.length === 0
  const groups = (data?.groups ?? []).filter((g) => !query || groupMatches(query, g))

  const newGroup = (
    <Button className="shrink-0" onClick={() => setCreating(true)}>
      <PlusIcon data-slot="icon" />
      New group
    </Button>
  )

  return (
    <PageContentBlock title="Groups · Admin · Wisconsin AUV Auth">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <Heading>Groups</Heading>
        {!empty && (
          <div className="flex w-full gap-3 sm:w-auto">
            <div className="min-w-0 grow sm:w-64">
              <InputGroup>
                <MagnifyingGlassIcon data-slot="icon" />
                <Input
                  type="search"
                  aria-label="Search groups"
                  placeholder="Search"
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                />
              </InputGroup>
            </div>
            {newGroup}
          </div>
        )}
      </div>

      {isPending ? (
        <PageSpinner />
      ) : error ? (
        <QueryError title="Could not load groups" error={error} className="mt-8" />
      ) : empty ? (
        <div className="mt-8 flex flex-col items-center rounded-xl border border-dashed border-zinc-950/15 px-6 py-16 text-center dark:border-white/15">
          <UserGroupIcon className="size-10 text-zinc-400 dark:text-zinc-500" />
          <Subheading className="mt-4">No groups yet</Subheading>
          <Text className="mt-1 mb-6 max-w-sm text-balance">
            A group gives everyone in it the same access to apps, so you don’t have to set it person
            by person.
          </Text>
          {newGroup}
        </div>
      ) : groups.length === 0 ? (
        <p className="py-10 text-center text-sm/6 text-zinc-500 dark:text-zinc-400">
          No groups match “{search.trim()}”
        </p>
      ) : (
        <Table className="mt-8 [--gutter:--spacing(6)] lg:[--gutter:--spacing(10)]">
          <TableHead>
            <TableRow>
              <TableHeader>Group</TableHeader>
              <TableHeader>Members</TableHeader>
              <TableHeader>Apps</TableHeader>
              <TableHeader className="relative w-0">
                <span className="sr-only">Actions</span>
              </TableHeader>
            </TableRow>
          </TableHead>
          <TableBody>
            {groups.map((summary) => {
              const { group, description, members, apps } = summary
              if (!group) return null
              return (
                <TableRow key={group.id}>
                  <TableCell>
                    <Link to={`/admin/groups/${group.id}`} className="group block w-fit">
                      <div className="font-medium text-zinc-950 group-hover:underline dark:text-white">
                        {group.name}
                      </div>
                      {description && (
                        <div className="line-clamp-2 w-48 whitespace-normal text-zinc-500 xl:w-64 dark:text-zinc-400">
                          {description}
                        </div>
                      )}
                    </Link>
                  </TableCell>
                  <TableCell>
                    <Members groupId={group.id} members={members} query={query} />
                  </TableCell>
                  <TableCell>
                    <div className="flex max-w-sm flex-wrap gap-x-4 gap-y-3">
                      {apps.length === 0 && (
                        <span className="text-zinc-500 dark:text-zinc-400">None yet</span>
                      )}
                      {apps.map(({ app, role }) =>
                        app ? <Grant key={app.id} app={app} role={role} /> : null,
                      )}
                    </div>
                  </TableCell>
                  <TableCell className="text-right">
                    <GroupMenu summary={summary} group={group} />
                  </TableCell>
                </TableRow>
              )
            })}
          </TableBody>
        </Table>
      )}

      <GroupDialog
        open={creating}
        onClose={() => setCreating(false)}
        onCreated={(id) => void navigate(`/admin/groups/${id}`)}
      />
    </PageContentBlock>
  )
}
