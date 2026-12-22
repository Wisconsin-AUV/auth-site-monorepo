import { useMutation, useQuery } from '@connectrpc/connect-query'
import { PlusIcon } from '@heroicons/react/20/solid'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { FormError, QueryError } from '@/components/ui/Callout'
import {
  Dialog,
  DialogActions,
  DialogBody,
  DialogDescription,
  DialogTitle,
} from '@/components/ui/Dialog'
import { FieldGroup } from '@/components/ui/Fieldset'
import { Heading } from '@/components/ui/Heading'
import LoadingSpinner from '@/components/ui/LoadingSpinner'
import PageContentBlock from '@/components/ui/PageContentBlock'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/Table'
import { AppService, type CreateAppResponse } from '@/gen/wisconsinauv/auth/v1/app_pb'
import { parseUris } from '@/lib/app'
import { formatNumber } from '@/lib/format'
import { refreshAccess } from '@/lib/queryClient'
import { AppCredentials, AppFormFields } from './AppForm'
import { AppLink } from './Cells'

const blank = { name: '', url: '', signInUris: '', signOutUris: '', backchannelLogoutUri: '' }

function NewApp({
  onClose,
  onCreated,
}: {
  onClose: () => void
  // While the secret is on screen, only Done closes the dialog.
  onCreated: () => void
}) {
  const [form, setForm] = useState(blank)
  const [created, setCreated] = useState<CreateAppResponse | null>(null)
  const signInUris = parseUris(form.signInUris)
  const signOutUris = parseUris(form.signOutUris)
  const create = useMutation(AppService.method.createApp, {
    // The response has the secret, so nothing keeps it after this unmounts.
    gcTime: 0,
    onSuccess: async (res) => {
      setCreated(res)
      onCreated()
      await refreshAccess()
    },
  })

  if (created) {
    return (
      <>
        <DialogTitle>Connect {created.app?.name}</DialogTitle>
        <DialogDescription>Copy these into the app’s settings.</DialogDescription>
        <DialogBody>
          <AppCredentials
            issuer={created.issuer}
            clientId={created.app?.id ?? ''}
            clientSecret={created.clientSecret}
            signInUris={signInUris}
            signOutUris={signOutUris}
          />
        </DialogBody>
        <DialogActions>
          <Button plain onClick={onClose}>
            Done
          </Button>
          <Button color="sky" to={`/admin/apps/${created.app?.id}`}>
            Choose who can use it
          </Button>
        </DialogActions>
      </>
    )
  }

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        create.mutate({ settings: { ...form, signInUris, signOutUris } })
      }}
    >
      <DialogTitle>New app</DialogTitle>
      <DialogBody>
        <FieldGroup>
          <AppFormFields
            value={form}
            onChange={(change) => setForm((f) => ({ ...f, ...change }))}
          />
          <FormError error={create.error} />
        </FieldGroup>
      </DialogBody>
      <DialogActions>
        <Button plain onClick={onClose}>
          Cancel
        </Button>
        <Button type="submit" color="sky" disabled={create.isPending}>
          Create app
        </Button>
      </DialogActions>
    </form>
  )
}

export function AppsPage() {
  const { data, isPending, error } = useQuery(AppService.method.listApps, {})
  const [creating, setCreating] = useState(false)
  const [showingSecret, setShowingSecret] = useState(false)
  const close = () => {
    setCreating(false)
    setShowingSecret(false)
  }

  return (
    <PageContentBlock title="Apps · Admin · Wisconsin AUV Auth">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <Heading>Apps</Heading>
        <Button color="sky" onClick={() => setCreating(true)}>
          <PlusIcon data-slot="icon" />
          New app
        </Button>
      </div>

      {isPending ? (
        <div className="flex justify-center py-16">
          <LoadingSpinner />
        </div>
      ) : error ? (
        <QueryError title="Could not load apps" error={error} className="mt-8" />
      ) : data.apps.length === 0 ? (
        <p className="py-10 text-center text-sm/6 text-zinc-500 dark:text-zinc-400">No apps yet</p>
      ) : (
        <Table className="mt-8 [--gutter:--spacing(6)] lg:[--gutter:--spacing(10)]">
          <TableHead>
            <TableRow>
              <TableHeader>App</TableHeader>
              <TableHeader>Who can use it</TableHeader>
              <TableHeader className="text-right">People</TableHeader>
              <TableHeader className="text-right">Roles</TableHeader>
            </TableRow>
          </TableHead>
          <TableBody>
            {data.apps.map((a) => (
              <TableRow key={a.app?.id}>
                <TableCell>{a.app && <AppLink app={a.app} />}</TableCell>
                <TableCell className="text-zinc-500 dark:text-zinc-400">
                  {a.open ? 'Everyone' : 'Only some people'}
                </TableCell>
                <TableCell className="text-right tabular-nums">
                  {formatNumber(a.userCount)}
                </TableCell>
                <TableCell className="text-right tabular-nums">
                  {formatNumber(a.roleCount)}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}

      <Dialog open={creating} onClose={() => !showingSecret && close()} size="lg">
        <NewApp onClose={close} onCreated={() => setShowingSecret(true)} />
      </Dialog>
    </PageContentBlock>
  )
}
