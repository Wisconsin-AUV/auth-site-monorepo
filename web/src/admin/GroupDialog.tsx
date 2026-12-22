import { useMutation } from '@connectrpc/connect-query'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { FormError } from '@/components/ui/Callout'
import { Dialog, DialogActions, DialogBody, DialogTitle } from '@/components/ui/Dialog'
import { Field, FieldGroup, Label } from '@/components/ui/Fieldset'
import { Input } from '@/components/ui/Input'
import { GroupService, type GroupSummary } from '@/gen/wisconsinauv/auth/v1/group_pb'
import { refreshAccess } from '@/lib/queryClient'

function GroupForm({
  existing,
  onClose,
  onCreated,
}: {
  existing?: GroupSummary
  onClose: () => void
  onCreated?: (id: string) => void
}) {
  const [name, setName] = useState(existing?.group?.name ?? '')
  const [description, setDescription] = useState(existing?.description ?? '')
  const create = useMutation(GroupService.method.createGroup, {
    onSuccess: async (res) => {
      await refreshAccess()
      onClose()
      if (res.group) onCreated?.(res.group.id)
    },
  })
  const update = useMutation(GroupService.method.updateGroup, {
    onSuccess: async () => {
      await refreshAccess()
      onClose()
    },
  })

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        if (existing?.group) update.mutate({ id: existing.group.id, name, description })
        else create.mutate({ name, description })
      }}
    >
      <DialogTitle>{existing ? 'Edit group' : 'New group'}</DialogTitle>
      <DialogBody>
        <FieldGroup>
          <Field>
            <Label>Name</Label>
            <Input
              value={name}
              onChange={(e) => setName(e.target.value)}
              autoComplete="off"
              placeholder="Leads"
              required
              maxLength={100}
            />
          </Field>
          <Field>
            <Label>Description</Label>
            <Input
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              autoComplete="off"
              placeholder="Optional"
              maxLength={200}
            />
          </Field>
          <FormError error={create.error ?? update.error} />
        </FieldGroup>
      </DialogBody>
      <DialogActions>
        <Button plain onClick={onClose}>
          Cancel
        </Button>
        <Button type="submit" color="sky" disabled={create.isPending || update.isPending}>
          {existing ? 'Save' : 'Create group'}
        </Button>
      </DialogActions>
    </form>
  )
}

// GroupDialog makes a group, or edits existing.
export function GroupDialog({
  open,
  onClose,
  existing,
  onCreated,
}: {
  open: boolean
  onClose: () => void
  existing?: GroupSummary
  onCreated?: (id: string) => void
}) {
  return (
    <Dialog open={open} onClose={onClose} size="md">
      <GroupForm existing={existing} onClose={onClose} onCreated={onCreated} />
    </Dialog>
  )
}
