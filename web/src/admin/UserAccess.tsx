import { useMutation, useQuery } from '@connectrpc/connect-query'
import { BadgeButton } from '@wisconsin-auv/ui/Badge'
import { Button } from '@wisconsin-auv/ui/Button'
import { FormError, QueryError } from '@wisconsin-auv/ui/Callout'
import { CheckList } from '@wisconsin-auv/ui/CheckList'
import { Dialog, DialogActions, DialogBody, DialogTitle } from '@wisconsin-auv/ui/Dialog'
import { Subheading } from '@wisconsin-auv/ui/Heading'
import LoadingSpinner from '@wisconsin-auv/ui/LoadingSpinner'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@wisconsin-auv/ui/Table'
import { useState } from 'react'
import { AccessService } from '@/gen/wisconsinauv/auth/v1/access_pb'
import { GroupService } from '@/gen/wisconsinauv/auth/v1/group_pb'
import type { Group, User } from '@/gen/wisconsinauv/auth/v1/user_pb'
import { refreshAccess } from '@/lib/queryClient'
import { AccessSummary, AppLink } from './Cells'
import { ChangeAccess } from './ChangeAccess'

function GroupsForm({
  user,
  groups,
  onClose,
}: {
  user: User
  groups: Group[]
  onClose: () => void
}) {
  const { data, isPending, error } = useQuery(GroupService.method.listGroups, {})
  const [picked, setPicked] = useState(groups.map((g) => g.id))
  const [saving, setSaving] = useState(false)
  const [saveError, setSaveError] = useState<unknown>(null)
  const add = useMutation(GroupService.method.addGroupMembers)
  const remove = useMutation(GroupService.method.removeGroupMember)

  async function save() {
    const current = groups.map((g) => g.id)
    setSaving(true)
    setSaveError(null)
    try {
      // Adds first, so moving an admin between two groups never leaves them
      // without the role, which the API refuses for your own account.
      for (const groupId of picked.filter((id) => !current.includes(id))) {
        await add.mutateAsync({ groupId, userIds: [user.id] })
      }
      for (const groupId of current.filter((id) => !picked.includes(id))) {
        await remove.mutateAsync({ groupId, userId: user.id })
      }
      await refreshAccess()
      onClose()
    } catch (err) {
      // Some may have been saved before this one failed.
      setSaveError(err)
      await refreshAccess()
    } finally {
      setSaving(false)
    }
  }

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        void save()
      }}
    >
      <DialogTitle>Groups for {user.name}</DialogTitle>
      <DialogBody>
        {isPending ? (
          <LoadingSpinner />
        ) : error ? (
          <QueryError title="Could not load groups" error={error} />
        ) : (
          <CheckList
            label="Groups"
            options={data.groups.flatMap(({ group, description }) =>
              group ? [{ id: group.id, name: group.name, detail: description }] : [],
            )}
            selected={picked}
            onChange={setPicked}
          />
        )}
        <FormError error={saveError} className="mt-6" />
      </DialogBody>
      <DialogActions>
        <Button plain onClick={onClose}>
          Cancel
        </Button>
        <Button type="submit" disabled={!data || saving}>
          Save
        </Button>
      </DialogActions>
    </form>
  )
}

function UserGroups({ user, groups }: { user: User; groups: Group[] }) {
  const [editing, setEditing] = useState(false)
  return (
    <section className="mt-12">
      <div className="flex items-end justify-between gap-4">
        <Subheading>Groups</Subheading>
        <Button outline onClick={() => setEditing(true)}>
          Edit groups
        </Button>
      </div>
      {groups.length === 0 ? (
        <p className="mt-4 text-sm/6 text-zinc-500 dark:text-zinc-400">Not in any groups</p>
      ) : (
        <div className="mt-4 flex flex-wrap gap-1.5">
          {groups.map((g) => (
            <BadgeButton key={g.id} to={`/admin/groups/${g.id}`}>
              {g.name}
            </BadgeButton>
          ))}
        </div>
      )}
      <Dialog open={editing} onClose={setEditing} size="md">
        <GroupsForm user={user} groups={groups} onClose={() => setEditing(false)} />
      </Dialog>
    </section>
  )
}

export function UserAccess({ user }: { user: User }) {
  const { data, isPending, error } = useQuery(AccessService.method.listUserAccess, {
    userId: user.id,
  })
  if (isPending) return <LoadingSpinner className="mt-12 size-6 text-gray-500" />
  if (error) {
    return <QueryError title="Could not load app access" error={error} className="mt-12" />
  }
  return (
    <>
      <section className="mt-12">
        <Subheading>App access</Subheading>
        <Table className="mt-4 [--gutter:--spacing(6)] lg:[--gutter:--spacing(10)]">
          <TableHead>
            <TableRow>
              <TableHeader>App</TableHeader>
              <TableHeader>Access</TableHeader>
              <TableHeader className="relative w-0">
                <span className="sr-only">Actions</span>
              </TableHeader>
            </TableRow>
          </TableHead>
          <TableBody>
            {data.apps.map(({ app, access }) =>
              app && access ? (
                <TableRow key={app.id}>
                  <TableCell>
                    <AppLink app={app} />
                  </TableCell>
                  <TableCell>
                    <AccessSummary access={access} />
                  </TableCell>
                  <TableCell className="text-right">
                    <ChangeAccess
                      person={user}
                      app={app}
                      access={access}
                      label={`Change access to ${app.name}`}
                    />
                  </TableCell>
                </TableRow>
              ) : null,
            )}
          </TableBody>
        </Table>
      </section>
      <UserGroups user={user} groups={data.groups} />
    </>
  )
}
