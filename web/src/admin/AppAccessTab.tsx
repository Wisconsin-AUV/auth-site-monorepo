import { useMutation, useQuery } from '@connectrpc/connect-query'
import { MagnifyingGlassIcon } from '@heroicons/react/20/solid'
import { useDeferredValue, useState } from 'react'
import { Link } from 'react-router'
import { UserLink } from '@/components/UserLink'
import { Button } from '@/components/ui/Button'
import { FormError, QueryError } from '@/components/ui/Callout'
import { Description, Field, Label } from '@/components/ui/Fieldset'
import { Subheading } from '@/components/ui/Heading'
import { Input, InputGroup } from '@/components/ui/Input'
import LoadingSpinner from '@/components/ui/LoadingSpinner'
import { Listbox, ListboxLabel, ListboxOption } from '@/components/ui/Listbox'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/Table'
import { AccessService, AccessSource, type AppSummary } from '@/gen/wisconsinauv/auth/v1/access_pb'
import { AppService, type GetAppResponse } from '@/gen/wisconsinauv/auth/v1/app_pb'
import { GroupService } from '@/gen/wisconsinauv/auth/v1/group_pb'
import { offeredRoles } from '@/lib/access'
import { flash } from '@/lib/flash'
import { formatNumber, plural } from '@/lib/format'
import { refreshAccess } from '@/lib/queryClient'
import { AccessSummary, RoleName } from './Cells'
import { ChangeAccess } from './ChangeAccess'
import { AddGrant, GrantActions } from './GroupGrants'
import { RoleSelect } from './RoleSelect'

interface Props {
  app: AppSummary
  settings: GetAppResponse
}

function OpenForm({ app, settings }: Props) {
  const [open, setOpen] = useState(settings.open)
  const [role, setRole] = useState(settings.defaultRoleKey)
  const save = useMutation(AppService.method.setAppOpen, {
    onSuccess: async () => {
      await refreshAccess()
      flash.success('Access saved')
    },
  })
  const changed = open !== settings.open || (open && role !== settings.defaultRoleKey)

  return (
    <form
      className="mt-10"
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate({ id: app.id, open, defaultRoleKey: open ? role : '' })
      }}
    >
      <div className="grid grid-cols-1 items-start gap-6 sm:grid-cols-2">
        <Field>
          <Label>Who can use it</Label>
          <Listbox
            value={open ? 'everyone' : 'some'}
            onChange={(who) => setOpen(who === 'everyone')}
          >
            <ListboxOption value="some">
              <ListboxLabel>Only some people</ListboxLabel>
            </ListboxOption>
            <ListboxOption value="everyone">
              <ListboxLabel>Everyone</ListboxLabel>
            </ListboxOption>
          </Listbox>
          <Description>
            {open
              ? 'Anyone with an account, unless their groups or their own setting say otherwise.'
              : 'People in the groups below, and anyone given access themselves.'}
          </Description>
        </Field>
        {open && offeredRoles(settings.roles, [settings.defaultRoleKey]).length > 0 && (
          <Field>
            <Label>Default role</Label>
            <RoleSelect
              roles={settings.roles}
              current={settings.defaultRoleKey}
              value={role}
              onChange={setRole}
            />
            <Description>
              For people who don’t get one from a group or their own setting.
            </Description>
          </Field>
        )}
      </div>
      <FormError error={save.error} className="mt-6" />
      {changed && (
        <div className="mt-6 flex justify-end">
          <Button type="submit" disabled={save.isPending}>
            Save
          </Button>
        </div>
      )}
    </form>
  )
}

function Groups({ app, settings }: Props) {
  const all = useQuery(GroupService.method.listGroups, {})
  const added = settings.groups.map((g) => g.group?.id)
  const choices = (all.data?.groups ?? []).flatMap((g) =>
    g.group && !added.includes(g.group.id) ? [g.group] : [],
  )

  return (
    <section className="mt-12">
      <div className="flex items-end justify-between gap-4">
        <Subheading>Groups</Subheading>
        <AddGrant
          label="Add group"
          title={`Add a group to ${app.name}`}
          app={app}
          choices={choices}
        />
      </div>
      {settings.groups.length === 0 ? (
        <p className="mt-4 text-sm/6 text-zinc-500 dark:text-zinc-400">
          {all.data?.groups.length === 0 ? (
            <>
              No groups yet. Make one in{' '}
              <Link to="/admin/groups" className="underline">
                Groups
              </Link>
              .
            </>
          ) : (
            'No groups give access to this app'
          )}
        </p>
      ) : (
        <Table className="mt-4 [--gutter:--spacing(6)] lg:[--gutter:--spacing(10)]">
          <TableHead>
            <TableRow>
              <TableHeader>Group</TableHeader>
              <TableHeader>Role</TableHeader>
              <TableHeader className="text-right">Members</TableHeader>
              <TableHeader className="relative w-0">
                <span className="sr-only">Actions</span>
              </TableHeader>
            </TableRow>
          </TableHead>
          <TableBody>
            {settings.groups.map(({ group, role, memberCount }) =>
              group ? (
                <TableRow key={group.id}>
                  <TableCell>
                    <Link
                      to={`/admin/groups/${group.id}`}
                      className="font-medium text-zinc-950 hover:underline dark:text-white"
                    >
                      {group.name}
                    </Link>
                  </TableCell>
                  <TableCell>
                    <RoleName role={role} />
                  </TableCell>
                  <TableCell className="text-right tabular-nums">
                    {formatNumber(memberCount)}
                  </TableCell>
                  <TableCell className="text-right">
                    <GrantActions
                      app={app}
                      group={group}
                      roleKey={role?.key ?? ''}
                      subject="group"
                    />
                  </TableCell>
                </TableRow>
              ) : null,
            )}
          </TableBody>
        </Table>
      )}
    </section>
  )
}

function People({ app }: { app: AppSummary }) {
  const { data, isPending, error } = useQuery(AccessService.method.listAppAccess, { appId: app.id })
  const [search, setSearch] = useState('')
  const query = useDeferredValue(search.trim().toLowerCase())
  const all = data?.users ?? []
  const people = all.filter(
    ({ user, email }) =>
      !query ||
      user?.name.toLowerCase().includes(query) ||
      user?.username.includes(query) ||
      email.includes(query),
  )

  return (
    <section className="mt-12">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <Subheading>People</Subheading>
          {data && (
            <p className="text-sm/6 text-zinc-500 dark:text-zinc-400">
              {plural(all.filter((p) => p.access?.allowed).length, 'person', 'people')} can use it
            </p>
          )}
        </div>
        <div className="w-full sm:max-w-xs">
          <InputGroup>
            <MagnifyingGlassIcon data-slot="icon" />
            <Input
              type="search"
              aria-label="Search people"
              placeholder="Search"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
          </InputGroup>
        </div>
      </div>
      {isPending ? (
        <div className="flex justify-center py-16">
          <LoadingSpinner />
        </div>
      ) : error ? (
        <QueryError title="Could not load people" error={error} className="mt-4" />
      ) : people.length === 0 ? (
        <p className="py-10 text-center text-sm/6 text-zinc-500 dark:text-zinc-400">
          {query ? `Nobody matches “${search.trim()}”` : 'Nobody has an account yet'}
        </p>
      ) : (
        <Table className="mt-4 [--gutter:--spacing(6)] lg:[--gutter:--spacing(10)]">
          <TableHead>
            <TableRow>
              <TableHeader>Person</TableHeader>
              <TableHeader>Access</TableHeader>
              <TableHeader className="relative w-0">
                <span className="sr-only">Actions</span>
              </TableHeader>
            </TableRow>
          </TableHead>
          <TableBody>
            {people.map(({ user, email, access }) =>
              user && access ? (
                <TableRow key={user.id}>
                  <TableCell>
                    <UserLink
                      user={user}
                      email={email}
                      disabled={access.source === AccessSource.DEACTIVATED}
                    />
                  </TableCell>
                  <TableCell>
                    <AccessSummary access={access} />
                  </TableCell>
                  <TableCell className="text-right">
                    <ChangeAccess
                      person={user}
                      app={app}
                      access={access}
                      label={`Change access for ${user.name}`}
                    />
                  </TableCell>
                </TableRow>
              ) : null,
            )}
          </TableBody>
        </Table>
      )}
    </section>
  )
}

export function AppAccessTab({ app, settings }: Props) {
  return (
    <>
      {!app.internal && (
        <OpenForm
          key={`${settings.open} ${settings.defaultRoleKey}`}
          app={app}
          settings={settings}
        />
      )}
      <Groups app={app} settings={settings} />
      <People app={app} />
    </>
  )
}
