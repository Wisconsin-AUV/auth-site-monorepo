import { createConnectQueryKey, useMutation, useQuery } from '@connectrpc/connect-query'
import {
  EllipsisHorizontalIcon,
  PencilSquareIcon,
  TrashIcon,
  UserPlusIcon,
} from '@heroicons/react/20/solid'
import { Button } from '@wisconsin-auv/ui/Button'
import { FormError, QueryError } from '@wisconsin-auv/ui/Callout'
import { CheckList } from '@wisconsin-auv/ui/CheckList'
import { ConfirmAlert } from '@wisconsin-auv/ui/ConfirmAlert'
import { Dialog, DialogActions, DialogBody, DialogTitle } from '@wisconsin-auv/ui/Dialog'
import {
  Dropdown,
  DropdownButton,
  DropdownDivider,
  DropdownItem,
  DropdownLabel,
  DropdownMenu,
} from '@wisconsin-auv/ui/Dropdown'
import LoadingSpinner from '@wisconsin-auv/ui/LoadingSpinner'
import { flash } from '@wisconsin-auv/ui/flash'
import { useState } from 'react'
import {
  GroupService,
  type GroupMember,
  type GroupSummary,
} from '@/gen/wisconsinauv/auth/v1/group_pb'
import { UserService, type Group } from '@/gen/wisconsinauv/auth/v1/user_pb'
import { plural } from '@/lib/format'
import { queryClient, refreshAccess } from '@/lib/queryClient'
import { GroupDialog } from './GroupDialog'

function AddMembersForm({
  group,
  members,
  onClose,
}: {
  group: Group
  members: GroupMember[]
  onClose: () => void
}) {
  const { data, isPending, error } = useQuery(UserService.method.listUsers, {})
  const [picked, setPicked] = useState<string[]>([])
  const add = useMutation(GroupService.method.addGroupMembers, {
    onSuccess: async () => {
      await refreshAccess()
      onClose()
    },
  })
  const already = new Set(members.map((m) => m.user?.id))
  const people = (data?.users ?? []).filter((u) => !already.has(u.id))

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        add.mutate({ groupId: group.id, userIds: picked })
      }}
    >
      <DialogTitle>Add people to {group.name}</DialogTitle>
      <DialogBody>
        {isPending ? (
          <LoadingSpinner />
        ) : error ? (
          <QueryError title="Could not load people" error={error} />
        ) : (
          <CheckList
            label="People"
            options={people.map((u) => ({ id: u.id, name: u.name, detail: u.email }))}
            selected={picked}
            onChange={setPicked}
          />
        )}
        <FormError error={add.error} className="mt-6" />
      </DialogBody>
      <DialogActions>
        <Button plain onClick={onClose}>
          Cancel
        </Button>
        <Button type="submit" disabled={picked.length === 0 || add.isPending}>
          {picked.length === 0 ? 'Add' : `Add ${plural(picked.length, 'person', 'people')}`}
        </Button>
      </DialogActions>
    </form>
  )
}

export function AddMembers({
  open,
  ...props
}: {
  open: boolean
  group: Group
  members: GroupMember[]
  onClose: () => void
}) {
  return (
    <Dialog open={open} onClose={props.onClose} size="md">
      <AddMembersForm {...props} />
    </Dialog>
  )
}

export function DeleteGroup({
  open,
  onClose,
  group,
  onDeleted,
}: {
  open: boolean
  onClose: () => void
  group: Group
  // Runs before anything reloads, so a page about the group can leave first.
  onDeleted: () => void | Promise<void>
}) {
  const remove = useMutation(GroupService.method.deleteGroup, {
    onSuccess: async () => {
      await onDeleted()
      // A page about the group is still up for a moment after it navigates away, so refreshAccess
      // would ask for the deleted group again.
      queryClient.removeQueries({
        queryKey: createConnectQueryKey({
          schema: GroupService.method.getGroup,
          input: { id: group.id },
          cardinality: 'finite',
        }),
      })
      flash.success(`${group.name} deleted`)
      await refreshAccess()
    },
  })
  return (
    <ConfirmAlert
      open={open}
      onClose={() => {
        onClose()
        remove.reset()
      }}
      onConfirm={() => remove.mutate({ id: group.id })}
      busy={remove.isPending}
      error={remove.error}
      title={`Delete ${group.name}?`}
      description="Its members lose what it gives them. Their accounts stay."
      confirmLabel="Delete group"
    />
  )
}

// GroupMenu is what an admin can do to a group from the list. summary needs its members.
export function GroupMenu({ summary, group }: { summary: GroupSummary; group: Group }) {
  const [dialog, setDialog] = useState<'edit' | 'add' | 'delete' | null>(null)
  const close = () => setDialog(null)
  return (
    <>
      <Dropdown>
        <DropdownButton plain aria-label={`Options for ${group.name}`}>
          <EllipsisHorizontalIcon data-slot="icon" />
        </DropdownButton>
        <DropdownMenu anchor="bottom end">
          <DropdownItem onClick={() => setDialog('add')}>
            <UserPlusIcon data-slot="icon" />
            <DropdownLabel>Add people</DropdownLabel>
          </DropdownItem>
          <DropdownItem onClick={() => setDialog('edit')}>
            <PencilSquareIcon data-slot="icon" />
            <DropdownLabel>Edit</DropdownLabel>
          </DropdownItem>
          <DropdownDivider />
          <DropdownItem onClick={() => setDialog('delete')}>
            <TrashIcon data-slot="icon" />
            <DropdownLabel>Delete</DropdownLabel>
          </DropdownItem>
        </DropdownMenu>
      </Dropdown>
      <AddMembers open={dialog === 'add'} onClose={close} group={group} members={summary.members} />
      <GroupDialog open={dialog === 'edit'} onClose={close} existing={summary} />
      <DeleteGroup open={dialog === 'delete'} onClose={close} group={group} onDeleted={close} />
    </>
  )
}
