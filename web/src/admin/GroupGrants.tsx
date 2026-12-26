import { useMutation, useQuery } from '@connectrpc/connect-query'
import { PlusIcon } from '@heroicons/react/20/solid'
import { Button } from '@wisconsin-auv/ui/Button'
import { FormError, QueryError } from '@wisconsin-auv/ui/Callout'
import { Combobox, ComboboxLabel, ComboboxOption } from '@wisconsin-auv/ui/Combobox'
import { ConfirmAlert } from '@wisconsin-auv/ui/ConfirmAlert'
import { Dialog, DialogActions, DialogBody, DialogTitle } from '@wisconsin-auv/ui/Dialog'
import { Field, FieldGroup, Label } from '@wisconsin-auv/ui/Fieldset'
import { useState } from 'react'
import { AccessService } from '@/gen/wisconsinauv/auth/v1/access_pb'
import { AppService } from '@/gen/wisconsinauv/auth/v1/app_pb'
import { offeredRoles } from '@/lib/access'
import { refreshAccess } from '@/lib/queryClient'
import { RoleSelect } from './RoleSelect'

interface Named {
  id: string
  name: string
}

// One of app and group is missing when adding, and picked from choices.
interface GrantProps {
  title: string
  app?: Named
  group?: Named
  choices?: Named[]
  roleKey?: string
  submitLabel: string
}

function GrantForm({
  title,
  app,
  group,
  choices = [],
  roleKey = '',
  submitLabel,
  onClose,
}: GrantProps & { onClose: () => void }) {
  const [picked, setPicked] = useState('')
  const [role, setRole] = useState(roleKey)
  const appId = app?.id ?? picked
  const groupId = group?.id ?? picked
  const settings = useQuery(AppService.method.getApp, { id: appId }, { enabled: appId !== '' })
  const roles = settings.data?.roles ?? []
  const save = useMutation(AccessService.method.setGroupAccess, {
    onSuccess: async () => {
      await refreshAccess()
      onClose()
    },
  })

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate({ groupId, appId, allowed: true, roleKey: role })
      }}
    >
      <DialogTitle>{title}</DialogTitle>
      <DialogBody>
        <FieldGroup>
          {(!app || !group) && (
            <Field>
              <Label>{app ? 'Group' : 'App'}</Label>
              <Combobox
                placeholder="Choose one"
                options={choices}
                value={choices.find((c) => c.id === picked) ?? null}
                onChange={(c) => {
                  setPicked(c?.id ?? '')
                  if (!app) setRole('')
                }}
                displayValue={(c) => c?.name}
              >
                {(c) => (
                  <ComboboxOption value={c}>
                    <ComboboxLabel>{c.name}</ComboboxLabel>
                  </ComboboxOption>
                )}
              </Combobox>
            </Field>
          )}
          {offeredRoles(roles, [roleKey]).length > 0 && (
            <Field>
              <Label>Role</Label>
              <RoleSelect roles={roles} current={roleKey} value={role} onChange={setRole} />
            </Field>
          )}
          {settings.error && (
            <QueryError title="Could not load the app’s roles" error={settings.error} />
          )}
          <FormError error={save.error} />
        </FieldGroup>
      </DialogBody>
      <DialogActions>
        <Button plain onClick={onClose}>
          Cancel
        </Button>
        <Button type="submit" disabled={!appId || !groupId || !settings.data || save.isPending}>
          {submitLabel}
        </Button>
      </DialogActions>
    </form>
  )
}

export function AddGrant({
  label,
  ...props
}: Omit<GrantProps, 'submitLabel' | 'roleKey'> & { label: string }) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button outline onClick={() => setOpen(true)} disabled={props.choices?.length === 0}>
        <PlusIcon data-slot="icon" />
        {label}
      </Button>
      <Dialog open={open} onClose={setOpen} size="md">
        <GrantForm {...props} submitLabel="Add" onClose={() => setOpen(false)} />
      </Dialog>
    </>
  )
}

// GrantActions changes or removes what one group gives in one app. subject is
// which of the two its row is about.
export function GrantActions({
  app,
  group,
  roleKey,
  subject,
}: {
  app: Named
  group: Named
  roleKey: string
  subject: 'app' | 'group'
}) {
  const [dialog, setDialog] = useState<'change' | 'remove' | null>(null)
  const close = () => setDialog(null)
  const remove = useMutation(AccessService.method.setGroupAccess, {
    onSuccess: async () => {
      await refreshAccess()
      close()
    },
  })
  const name = subject === 'app' ? app.name : group.name

  return (
    <>
      <Button plain onClick={() => setDialog('change')} aria-label={`Change ${name}`}>
        Change
      </Button>
      <Button plain onClick={() => setDialog('remove')} aria-label={`Remove ${name}`}>
        Remove
      </Button>
      <Dialog open={dialog === 'change'} onClose={close} size="md">
        <GrantForm
          title={`${group.name} in ${app.name}`}
          app={app}
          group={group}
          roleKey={roleKey}
          submitLabel="Save"
          onClose={close}
        />
      </Dialog>
      <ConfirmAlert
        open={dialog === 'remove'}
        onClose={() => {
          close()
          remove.reset()
        }}
        onConfirm={() => remove.mutate({ groupId: group.id, appId: app.id, allowed: false })}
        busy={remove.isPending}
        error={remove.error}
        title={`Remove ${app.name} from ${group.name}?`}
        description={`People in ${group.name} lose what it gives them in ${app.name}.`}
        confirmLabel="Remove"
      />
    </>
  )
}
