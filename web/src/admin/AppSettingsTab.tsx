import { timestampDate } from '@bufbuild/protobuf/wkt'
import { useMutation } from '@connectrpc/connect-query'
import { PlusIcon } from '@heroicons/react/20/solid'
import { useRef, useState } from 'react'
import { useNavigate } from 'react-router'
import { AppIcon } from '@/components/AppIcon'
import { ConfirmAlert } from '@/components/ConfirmAlert'
import { Button } from '@/components/ui/Button'
import { Callout, FormError } from '@/components/ui/Callout'
import { Checkbox, CheckboxField } from '@/components/ui/Checkbox'
import {
  Dialog,
  DialogActions,
  DialogBody,
  DialogDescription,
  DialogTitle,
} from '@/components/ui/Dialog'
import { Description, FieldGroup, Label } from '@/components/ui/Fieldset'
import { Subheading } from '@/components/ui/Heading'
import { Text } from '@/components/ui/Text'
import type { AppSummary } from '@/gen/wisconsinauv/auth/v1/access_pb'
import { AppService, type AppSecret, type GetAppResponse } from '@/gen/wisconsinauv/auth/v1/app_pb'
import { parseUris } from '@/lib/app'
import { flash } from '@/lib/flash'
import { formatDate } from '@/lib/format'
import { iconDataUrl } from '@/lib/icon'
import { refreshAccess } from '@/lib/queryClient'
import { AppCredentials, AppFormFields } from './AppForm'

const MAX_SECRETS = 2

interface Props {
  app: AppSummary
  settings: GetAppResponse
}

function Section({
  title,
  description,
  children,
}: {
  title: string
  description?: string
  children: React.ReactNode
}) {
  return (
    <section className="grid gap-x-8 gap-y-6 border-t border-zinc-950/5 py-10 sm:grid-cols-3 dark:border-white/5">
      <div className="space-y-1">
        <Subheading>{title}</Subheading>
        {description && <Text>{description}</Text>}
      </div>
      <div className="min-w-0 sm:col-span-2">{children}</div>
    </section>
  )
}

function IconField({
  app,
  icon,
  onChange,
}: {
  app: AppSummary
  icon: string
  onChange: (icon: string) => void
}) {
  const input = useRef<HTMLInputElement>(null)
  const [error, setError] = useState<unknown>(null)

  async function pick(file: File | undefined) {
    if (!file) return
    try {
      onChange(await iconDataUrl(file))
      setError(null)
    } catch (err) {
      setError(err)
    }
  }

  return (
    <fieldset aria-label="Icon">
      <div className="flex items-center gap-4">
        <AppIcon app={{ id: app.id, name: app.name, icon }} className="size-12 text-xl" />
        <input
          ref={input}
          type="file"
          accept="image/png,image/jpeg,image/webp"
          aria-label="Icon file"
          hidden
          onChange={(e) => {
            void pick(e.target.files?.[0])
            // Lets the same file be picked again.
            e.target.value = ''
          }}
        />
        <Button outline onClick={() => input.current?.click()}>
          {icon ? 'Change icon' : 'Upload icon'}
        </Button>
        {icon && (
          <Button plain onClick={() => onChange('')}>
            Remove icon
          </Button>
        )}
      </div>
      <FormError error={error} className="mt-4" />
    </fieldset>
  )
}

function SettingsForm({ app, settings: { settings } }: Props) {
  const saved = {
    name: settings?.name ?? '',
    url: settings?.url ?? '',
    icon: settings?.icon ?? '',
    signInUris: settings?.signInUris.join('\n') ?? '',
    signOutUris: settings?.signOutUris.join('\n') ?? '',
    backchannelLogoutUri: settings?.backchannelLogoutUri ?? '',
    allowWithoutPkce: settings?.allowWithoutPkce ?? false,
  }
  const [form, setForm] = useState(saved)
  const change = (c: Partial<typeof form>) => setForm((f) => ({ ...f, ...c }))
  const update = useMutation(AppService.method.updateApp, {
    onSuccess: async () => {
      await refreshAccess()
      flash.success('App saved')
    },
  })

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        update.mutate({
          id: app.id,
          settings: {
            ...form,
            signInUris: parseUris(form.signInUris),
            signOutUris: parseUris(form.signOutUris),
          },
        })
      }}
    >
      <FieldGroup>
        <IconField app={app} icon={form.icon} onChange={(icon) => change({ icon })} />
        <AppFormFields value={form} onChange={change} />
        <div data-slot="control">
          <CheckboxField>
            <Checkbox
              color="sky"
              checked={form.allowWithoutPkce}
              onChange={(allowWithoutPkce) => change({ allowWithoutPkce })}
            />
            <Label>Allow sign-in without PKCE</Label>
            <Description>Only for an app that can’t do PKCE.</Description>
          </CheckboxField>
          {form.allowWithoutPkce && (
            <Callout type="warning" className="mt-4">
              PKCE stops someone who copies a sign-in code from using it. Without it, only the
              client secret protects sign-ins to this app.
            </Callout>
          )}
        </div>
        <FormError error={update.error} />
      </FieldGroup>
      <div className="mt-8 flex justify-end">
        <Button
          type="submit"
          color="sky"
          disabled={JSON.stringify(form) === JSON.stringify(saved) || update.isPending}
        >
          Save
        </Button>
      </div>
    </form>
  )
}

function DeleteSecret({
  app,
  secret,
  only,
}: {
  app: AppSummary
  secret: AppSecret
  only: boolean
}) {
  const [open, setOpen] = useState(false)
  const remove = useMutation(AppService.method.deleteAppSecret, {
    onSuccess: async () => {
      setOpen(false)
      await refreshAccess()
    },
  })
  const added = secret.createdAt ? formatDate(timestampDate(secret.createdAt)) : ''
  return (
    <li className="flex items-center justify-between gap-4 py-3 first:pt-0">
      <span className="text-sm/6 text-zinc-950 dark:text-white">Added {added}</span>
      <Button
        plain
        disabled={only}
        aria-label={`Delete the secret added ${added}`}
        onClick={() => setOpen(true)}
      >
        Delete
      </Button>
      <ConfirmAlert
        open={open}
        onClose={() => {
          setOpen(false)
          remove.reset()
        }}
        onConfirm={() => remove.mutate({ appId: app.id, id: secret.id })}
        busy={remove.isPending}
        error={remove.error}
        title="Delete this secret?"
        description={`If ${app.name} still uses it, nobody can sign in to ${app.name} until it gets the other one.`}
        confirmLabel="Delete secret"
      />
    </li>
  )
}

function Secrets({ app, settings }: Props) {
  const { secrets } = settings
  const [secret, setSecret] = useState('')
  const [open, setOpen] = useState(false)
  const create = useMutation(AppService.method.createAppSecret, {
    // The response has the secret, so nothing keeps it after this unmounts.
    gcTime: 0,
    onSuccess: async (res) => {
      setSecret(res.clientSecret)
      setOpen(true)
      await refreshAccess()
    },
    onError: (err) => flash.error('Could not make a secret', err),
  })

  return (
    <>
      <ul className="divide-y divide-zinc-950/5 dark:divide-white/5">
        {secrets.map((s) => (
          <DeleteSecret key={s.id} app={app} secret={s} only={secrets.length === 1} />
        ))}
      </ul>
      <div className="mt-4 flex flex-wrap items-center gap-4">
        <Button
          outline
          disabled={secrets.length >= MAX_SECRETS || create.isPending}
          onClick={() => create.mutate({ appId: app.id })}
        >
          <PlusIcon data-slot="icon" />
          New secret
        </Button>
        {secrets.length >= MAX_SECRETS && <Text>Delete one to make another.</Text>}
      </div>
      {/* Only Done closes this, since the secret can't be shown again. */}
      <Dialog open={open} onClose={() => {}} size="lg">
        <DialogTitle>New secret for {app.name}</DialogTitle>
        <DialogDescription>
          Copy it into the app’s settings. The other secret works until you delete it.
        </DialogDescription>
        <DialogBody>
          <AppCredentials
            issuer={settings.issuer}
            clientId={app.id}
            clientSecret={secret}
            signInUris={settings.settings?.signInUris ?? []}
            signOutUris={settings.settings?.signOutUris ?? []}
          />
        </DialogBody>
        <DialogActions>
          <Button
            color="sky"
            onClick={() => {
              setOpen(false)
              setSecret('')
              create.reset()
            }}
          >
            Done
          </Button>
        </DialogActions>
      </Dialog>
    </>
  )
}

function DeleteApp({ app }: { app: AppSummary }) {
  const navigate = useNavigate()
  const [open, setOpen] = useState(false)
  const remove = useMutation(AppService.method.deleteApp, {
    onSuccess: async () => {
      // Leaves first, since reloading this page would look for the deleted app.
      await navigate('/admin/apps')
      flash.success(`${app.name} deleted`)
      await refreshAccess()
    },
  })
  return (
    <>
      <Button color="red" onClick={() => setOpen(true)}>
        Delete app
      </Button>
      <ConfirmAlert
        open={open}
        onClose={() => {
          setOpen(false)
          remove.reset()
        }}
        onConfirm={() => remove.mutate({ id: app.id })}
        busy={remove.isPending}
        error={remove.error}
        title={`Delete ${app.name}?`}
        description="Nobody can sign in to it anymore, and its roles and who has them are gone. This can’t be undone."
        confirmLabel="Delete app"
      />
    </>
  )
}

export function AppSettingsTab({ app, settings }: Props) {
  return (
    <div className="mt-10">
      <Section title="Setup" description="Copy these into the app’s settings.">
        <AppCredentials
          issuer={settings.issuer}
          clientId={app.id}
          signInUris={settings.settings?.signInUris ?? []}
          signOutUris={settings.settings?.signOutUris ?? []}
        />
      </Section>
      <Section
        title="Client secrets"
        description="An app can have two, so you can replace one while the other still works."
      >
        <Secrets app={app} settings={settings} />
      </Section>
      <Section title="App">
        <SettingsForm key={JSON.stringify(settings.settings)} app={app} settings={settings} />
      </Section>
      <Section title="Delete">
        <DeleteApp app={app} />
      </Section>
    </div>
  )
}
