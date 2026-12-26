import { useMutation } from '@connectrpc/connect-query'
import { Button } from '@wisconsin-auv/ui/Button'
import { FormError, QueryError } from '@wisconsin-auv/ui/Callout'
import {
  DescriptionDetails,
  DescriptionList,
  DescriptionTerm,
} from '@wisconsin-auv/ui/DescriptionList'
import { Dialog, DialogActions, DialogBody, DialogTitle } from '@wisconsin-auv/ui/Dialog'
import { FieldGroup } from '@wisconsin-auv/ui/Fieldset'
import { Subheading } from '@wisconsin-auv/ui/Heading'
import { useState } from 'react'
import { AttributeService, type Attribute } from '@/gen/wisconsinauv/auth/v1/attribute_pb'
import type { User } from '@/gen/wisconsinauv/auth/v1/user_pb'
import {
  AttributeFields,
  formatValue,
  fromValues,
  refreshAttributes,
  toValues,
  useAttributes,
} from './attributes'

function EditForm({
  user,
  attributes,
  onClose,
}: {
  user: User
  attributes: Attribute[]
  onClose: () => void
}) {
  const [values, setValues] = useState(() => toValues(user.attributes))
  const save = useMutation(AttributeService.method.setUserAttributes, {
    onSuccess: async () => {
      await refreshAttributes()
      onClose()
    },
  })
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate({ userId: user.id, values: fromValues(values) })
      }}
    >
      <DialogTitle>Attributes for {user.name}</DialogTitle>
      <DialogBody>
        <FieldGroup>
          <AttributeFields attributes={attributes} values={values} onChange={setValues} />
          <FormError error={save.error} />
        </FieldGroup>
      </DialogBody>
      <DialogActions>
        <Button plain onClick={onClose}>
          Cancel
        </Button>
        <Button type="submit" disabled={save.isPending}>
          Save
        </Button>
      </DialogActions>
    </form>
  )
}

export function UserAttributes({ user }: { user: User }) {
  const { data, error } = useAttributes()
  const [editing, setEditing] = useState(false)
  if (error) {
    return <QueryError title="Could not load attributes" error={error} className="mt-12" />
  }
  if (!data || data.attributes.length === 0) return null
  const values = toValues(user.attributes)
  const close = () => setEditing(false)
  return (
    <section className="mt-12">
      <div className="flex items-center justify-between gap-4">
        <Subheading>Attributes</Subheading>
        <Button plain aria-label="Edit attributes" onClick={() => setEditing(true)}>
          Edit
        </Button>
      </div>
      <DescriptionList className="mt-2">
        {data.attributes.flatMap((a) => [
          <DescriptionTerm key={a.id}>{a.label}</DescriptionTerm>,
          <DescriptionDetails key={`${a.id} value`} className="break-words">
            {formatValue(a, values[a.id]) || (
              <span className="text-zinc-500 dark:text-zinc-400">Not set</span>
            )}
          </DescriptionDetails>,
        ])}
      </DescriptionList>
      <Dialog open={editing} onClose={close} size="md">
        <EditForm user={user} attributes={data.attributes} onClose={close} />
      </Dialog>
    </section>
  )
}
