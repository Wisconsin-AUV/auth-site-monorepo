import { useMutation, useQuery } from '@connectrpc/connect-query'
import { PlusIcon } from '@heroicons/react/20/solid'
import { BackLink } from '@wisconsin-auv/ui/BackLink'
import { Badge } from '@wisconsin-auv/ui/Badge'
import { Button } from '@wisconsin-auv/ui/Button'
import { QueryError } from '@wisconsin-auv/ui/Callout'
import { Heading, Subheading } from '@wisconsin-auv/ui/Heading'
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
import { flash } from '@wisconsin-auv/ui/flash'
import { useState } from 'react'
import { useNavigate, useParams } from 'react-router'
import { When } from '@/components/When'
import { UserLink } from '@/components/UserLink'
import { AppService } from '@/gen/wisconsinauv/auth/v1/app_pb'
import {
  GroupService,
  type GroupApp,
  type GroupMember,
  type GroupSummary,
} from '@/gen/wisconsinauv/auth/v1/group_pb'
import type { Group } from '@/gen/wisconsinauv/auth/v1/user_pb'
import { refreshAccess } from '@/lib/queryClient'
import { AppLink, RoleName } from './Cells'
import { AddMembers, DeleteGroup } from './GroupActions'
import { GroupDialog } from './GroupDialog'
import { AddGrant, GrantActions } from './GroupGrants'

const tableClass = 'mt-4 [--gutter:--spacing(6)] lg:[--gutter:--spacing(10)]'

function GroupActions({ summary, group }: { summary: GroupSummary; group: Group }) {
  const navigate = useNavigate()
  const [dialog, setDialog] = useState<'edit' | 'delete' | null>(null)
  const close = () => setDialog(null)
  return (
    <div className="flex gap-3">
      <Button outline onClick={() => setDialog('edit')}>
        Edit
      </Button>
      <Button outline onClick={() => setDialog('delete')}>
        Delete
      </Button>
      <GroupDialog open={dialog === 'edit'} onClose={close} existing={summary} />
      <DeleteGroup
        open={dialog === 'delete'}
        onClose={close}
        group={group}
        onDeleted={() => navigate('/admin/groups')}
      />
    </div>
  )
}

function Apps({ group, apps }: { group: Group; apps: GroupApp[] }) {
  const all = useQuery(AppService.method.listApps, {})
  const added = apps.map((a) => a.app?.id)
  const choices = (all.data?.apps ?? []).flatMap(({ app }) =>
    app && !added.includes(app.id) ? [app] : [],
  )
  return (
    <section className="mt-10">
      <div className="flex items-end justify-between gap-4">
        <Subheading>Apps</Subheading>
        <AddGrant
          label="Add app"
          title={`Add an app to ${group.name}`}
          group={group}
          choices={choices}
        />
      </div>
      {apps.length === 0 ? (
        <p className="mt-4 text-sm/6 text-zinc-500 dark:text-zinc-400">
          This group doesn’t give access to any apps
        </p>
      ) : (
        <Table className={tableClass}>
          <TableHead>
            <TableRow>
              <TableHeader>App</TableHeader>
              <TableHeader>Role</TableHeader>
              <TableHeader className="relative w-0">
                <span className="sr-only">Actions</span>
              </TableHeader>
            </TableRow>
          </TableHead>
          <TableBody>
            {apps.map(({ app, role }) =>
              app ? (
                <TableRow key={app.id}>
                  <TableCell>
                    <AppLink app={app} />
                  </TableCell>
                  <TableCell>
                    <RoleName role={role} />
                  </TableCell>
                  <TableCell className="text-right">
                    <GrantActions app={app} group={group} roleKey={role?.key ?? ''} subject="app" />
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

function Members({ group, members }: { group: Group; members: GroupMember[] }) {
  const [adding, setAdding] = useState(false)
  const remove = useMutation(GroupService.method.removeGroupMember, {
    onSuccess: () => refreshAccess(),
    onError: (err) => flash.error('Could not remove them', err),
  })
  return (
    <section className="mt-12">
      <div className="flex items-end justify-between gap-4">
        <Subheading>Members</Subheading>
        <Button outline onClick={() => setAdding(true)}>
          <PlusIcon data-slot="icon" />
          Add people
        </Button>
      </div>
      {members.length === 0 ? (
        <p className="mt-4 text-sm/6 text-zinc-500 dark:text-zinc-400">Nobody is in this group</p>
      ) : (
        <Table className={tableClass}>
          <TableHead>
            <TableRow>
              <TableHeader>Person</TableHeader>
              <TableHeader>Added</TableHeader>
              <TableHeader className="relative w-0">
                <span className="sr-only">Actions</span>
              </TableHeader>
            </TableRow>
          </TableHead>
          <TableBody>
            {members.map(({ user, email, disabled, addedAt }) =>
              user ? (
                <TableRow key={user.id}>
                  <TableCell>
                    <UserLink
                      user={user}
                      email={email}
                      disabled={disabled}
                      badges={disabled && <Badge color="red">Deactivated</Badge>}
                    />
                  </TableCell>
                  <TableCell className="text-zinc-500 dark:text-zinc-400">
                    <When at={addedAt} />
                  </TableCell>
                  <TableCell className="text-right">
                    <Button
                      plain
                      aria-label={`Remove ${user.name}`}
                      disabled={remove.isPending}
                      onClick={() => remove.mutate({ groupId: group.id, userId: user.id })}
                    >
                      Remove
                    </Button>
                  </TableCell>
                </TableRow>
              ) : null,
            )}
          </TableBody>
        </Table>
      )}
      <AddMembers open={adding} onClose={() => setAdding(false)} group={group} members={members} />
    </section>
  )
}

export function GroupDetailPage() {
  const { id = '' } = useParams()
  const { data, isPending, error } = useQuery(GroupService.method.getGroup, { id })
  const summary = data?.group
  const group = summary?.group

  return (
    <PageContentBlock title={`${group?.name ?? 'Group'} · Admin · Wisconsin AUV Auth`}>
      <BackLink to="/admin/groups">Groups</BackLink>

      {isPending ? (
        <PageSpinner />
      ) : !data || !group ? (
        <QueryError title="Could not load the group" error={error} className="mt-8" />
      ) : (
        <>
          <div className="mt-4 flex flex-wrap items-center justify-between gap-4">
            <div className="min-w-0">
              <Heading>{group.name}</Heading>
              {summary.description && (
                <p className="text-sm/6 text-zinc-500 dark:text-zinc-400">{summary.description}</p>
              )}
            </div>
            <GroupActions summary={summary} group={group} />
          </div>
          <Apps group={group} apps={summary.apps} />
          <Members group={group} members={data.members} />
        </>
      )}
    </PageContentBlock>
  )
}
