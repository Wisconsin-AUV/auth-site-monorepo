import { useMutation, useQuery } from '@connectrpc/connect-query'
import { Button } from '@wisconsin-auv/ui/Button'
import { FormError, QueryError } from '@wisconsin-auv/ui/Callout'
import { Checkbox, CheckboxField, CheckboxGroup } from '@wisconsin-auv/ui/Checkbox'
import { Dialog, DialogActions, DialogBody, DialogTitle } from '@wisconsin-auv/ui/Dialog'
import { Description, Field, FieldGroup, Label } from '@wisconsin-auv/ui/Fieldset'
import { Listbox, ListboxLabel, ListboxOption } from '@wisconsin-auv/ui/Listbox'
import LoadingSpinner from '@wisconsin-auv/ui/LoadingSpinner'
import { useState } from 'react'
import { RemovedBadge } from '@/admin/Cells'
import {
  AccessService,
  AccessSource,
  type Access,
  type AppSummary,
} from '@/gen/wisconsinauv/auth/v1/access_pb'
import { AppService, type GetAppResponse } from '@/gen/wisconsinauv/auth/v1/app_pb'
import { accessSentence, inheritedAccess, offeredRoles } from '@/lib/access'
import { refreshAccess } from '@/lib/queryClient'

interface Props {
  person: { id: string; name: string }
  app: AppSummary
  access: Access
}

type Choice = 'inherit' | 'roles' | 'none'

function AccessForm({
  person,
  app,
  access,
  settings,
  onClose,
}: Props & { settings: GetAppResponse; onClose: () => void }) {
  const own = access.source === AccessSource.OWN
  const held = own ? access.roles.map((r) => r.key) : []
  const roles = offeredRoles(settings.roles, held)
  const [choice, setChoice] = useState<Choice>(!own ? 'inherit' : access.allowed ? 'roles' : 'none')
  const [picked, setPicked] = useState(access.roles.map((r) => r.key))
  const roleKeys = roles.map((r) => r.key).filter((key) => picked.includes(key))

  const save = useMutation(AccessService.method.setUserAccess, {
    onSuccess: async () => {
      await refreshAccess()
      onClose()
    },
  })

  const explain = {
    inherit: `This gives them: ${accessSentence(inheritedAccess(access.groups, settings))}.`,
    roles: 'This replaces what their groups give.',
    none: 'This keeps them out, whatever their groups give.',
  }

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate({
          userId: person.id,
          appId: app.id,
          own:
            choice === 'inherit'
              ? undefined
              : { allowed: choice === 'roles', roleKeys: choice === 'roles' ? roleKeys : [] },
        })
      }}
    >
      <DialogTitle>
        {person.name} in {app.name}
      </DialogTitle>
      <DialogBody>
        <FieldGroup>
          <Field>
            <Label>Access</Label>
            <Listbox value={choice} onChange={setChoice}>
              <ListboxOption value="inherit">
                <ListboxLabel>Use their groups</ListboxLabel>
              </ListboxOption>
              <ListboxOption value="roles">
                <ListboxLabel>{roles.length > 0 ? 'Specific roles' : 'Can use it'}</ListboxLabel>
              </ListboxOption>
              <ListboxOption value="none">
                <ListboxLabel>No access</ListboxLabel>
              </ListboxOption>
            </Listbox>
            <Description>{explain[choice]}</Description>
          </Field>
          {choice === 'roles' && roles.length > 0 && (
            <fieldset aria-label="Roles">
              <CheckboxGroup>
                {roles.map((r) => (
                  <CheckboxField key={r.key}>
                    <Checkbox
                      checked={picked.includes(r.key)}
                      onChange={(on) =>
                        setPicked((p) => (on ? [...p, r.key] : p.filter((key) => key !== r.key)))
                      }
                    />
                    <Label className="flex items-center gap-2">
                      {r.label}
                      {r.removed && <RemovedBadge />}
                    </Label>
                    {r.permissions.length > 0 && (
                      <Description>
                        {r.permissions.map((p) => (
                          <span key={p} className="block">
                            {p}
                          </span>
                        ))}
                      </Description>
                    )}
                  </CheckboxField>
                ))}
              </CheckboxGroup>
            </fieldset>
          )}
          <FormError error={save.error} />
        </FieldGroup>
      </DialogBody>
      <DialogActions>
        <Button plain onClick={onClose}>
          Cancel
        </Button>
        <Button
          type="submit"
          disabled={
            save.isPending || (choice === 'roles' && roles.length > 0 && roleKeys.length === 0)
          }
        >
          Save
        </Button>
      </DialogActions>
    </form>
  )
}

function AccessDialogContent(props: Props & { onClose: () => void }) {
  const { data, isPending, error } = useQuery(AppService.method.getApp, { id: props.app.id })
  if (data) return <AccessForm {...props} settings={data} />
  return (
    <>
      <DialogTitle>
        {props.person.name} in {props.app.name}
      </DialogTitle>
      <DialogBody>
        {isPending ? (
          <LoadingSpinner />
        ) : (
          <QueryError title="Could not load the app" error={error} />
        )}
      </DialogBody>
      <DialogActions>
        <Button plain onClick={props.onClose}>
          Cancel
        </Button>
      </DialogActions>
    </>
  )
}

// ChangeAccess is the button and dialog for one person's access to one app.
export function ChangeAccess({ label, ...props }: Props & { label: string }) {
  const [open, setOpen] = useState(false)
  // The API doesn't say what setting a deactivated person has, so changing it
  // here could replace one without showing it.
  if (props.access.source === AccessSource.DEACTIVATED) return null
  return (
    <>
      <Button plain onClick={() => setOpen(true)} aria-label={label}>
        Change
      </Button>
      <Dialog open={open} onClose={setOpen} size="md">
        <AccessDialogContent {...props} onClose={() => setOpen(false)} />
      </Dialog>
    </>
  )
}
