import { CopyField } from '@wisconsin-auv/ui/CopyButton'
import { Description, Field, FieldGroup, Label } from '@wisconsin-auv/ui/Fieldset'
import { Input } from '@wisconsin-auv/ui/Input'
import { Textarea } from '@wisconsin-auv/ui/Textarea'
import type { AppFields } from '@/lib/app'

export function AppFormFields({
  value,
  onChange,
}: {
  value: AppFields
  onChange: (change: Partial<AppFields>) => void
}) {
  return (
    <>
      <Field>
        <Label>Name</Label>
        <Input
          value={value.name}
          onChange={(e) => onChange({ name: e.target.value })}
          autoComplete="off"
          placeholder="Krill"
          required
          maxLength={100}
        />
      </Field>
      <Field>
        <Label>Link</Label>
        <Description>Where the app opens from everyone’s page of apps.</Description>
        <Input
          type="url"
          value={value.url}
          onChange={(e) => onChange({ url: e.target.value })}
          autoComplete="off"
          placeholder="Optional"
        />
      </Field>
      <Field>
        <Label>Sign-in return addresses</Label>
        <Description>
          Where the app gets people back after they sign in. One per line, exactly as the app sends
          them.
        </Description>
        <Textarea
          rows={2}
          value={value.signInUris}
          onChange={(e) => onChange({ signInUris: e.target.value })}
          placeholder="https://app.example.com/callback"
          spellCheck={false}
          required
        />
      </Field>
      <Field>
        <Label>Sign-out return addresses</Label>
        <Description>Where the app can send people after they sign out. One per line.</Description>
        <Textarea
          rows={2}
          value={value.signOutUris}
          onChange={(e) => onChange({ signOutUris: e.target.value })}
          placeholder="Optional"
          spellCheck={false}
        />
      </Field>
      <Field>
        <Label>Back-channel logout address</Label>
        <Description>
          Where we tell the app that someone was signed out or lost access. Without it, the app only
          finds out the next time it refreshes.
        </Description>
        <Input
          type="url"
          value={value.backchannelLogoutUri}
          onChange={(e) => onChange({ backchannelLogoutUri: e.target.value })}
          autoComplete="off"
          placeholder="Optional"
        />
      </Field>
    </>
  )
}

// What to copy into an app to connect it. The secret is only here right after
// it is made, since the API never returns it again.
export function AppCredentials({
  issuer,
  clientId,
  clientSecret,
  signInUris,
  signOutUris,
}: {
  issuer: string
  clientId: string
  clientSecret?: string
  signInUris: string[]
  signOutUris: string[]
}) {
  const uris = (label: string, all: string[]) =>
    all.map((uri, i) => (
      <CopyField key={uri} label={all.length > 1 ? `${label} ${i + 1}` : label} value={uri} />
    ))
  return (
    <FieldGroup>
      <CopyField label="Issuer" value={issuer} />
      <CopyField label="Client ID" value={clientId} />
      {clientSecret && (
        <CopyField
          label="Client secret"
          description="Shown once. Copy it before you close this."
          value={clientSecret}
        />
      )}
      {uris('Sign-in return address', signInUris)}
      {uris('Sign-out return address', signOutUris)}
    </FieldGroup>
  )
}
