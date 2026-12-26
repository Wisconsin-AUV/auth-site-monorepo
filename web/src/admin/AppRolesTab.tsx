import { useMutation } from '@connectrpc/connect-query'
import { ArrowDownIcon, ArrowUpIcon, PlusIcon, TrashIcon } from '@heroicons/react/20/solid'
import { Button } from '@wisconsin-auv/ui/Button'
import { FormError } from '@wisconsin-auv/ui/Callout'
import { Description, Field, Label } from '@wisconsin-auv/ui/Fieldset'
import { Subheading } from '@wisconsin-auv/ui/Heading'
import { Input } from '@wisconsin-auv/ui/Input'
import { Code, Text } from '@wisconsin-auv/ui/Text'
import { Textarea } from '@wisconsin-auv/ui/Textarea'
import { flash } from '@wisconsin-auv/ui/flash'
import { useState } from 'react'
import { flushSync } from 'react-dom'
import { When } from '@/components/When'
import type { AppSummary, Role } from '@/gen/wisconsinauv/auth/v1/access_pb'
import { AppService, type GetAppResponse } from '@/gen/wisconsinauv/auth/v1/app_pb'
import { refreshAccess } from '@/lib/queryClient'
import { RemovedBadge } from './Cells'

function RoleList({ roles }: { roles: Role[] }) {
  return (
    <ul className="mt-4 divide-y divide-zinc-950/5 border-y border-zinc-950/5 dark:divide-white/5 dark:border-white/5">
      {roles.map((r) => (
        <li key={r.key} className="grid gap-x-8 gap-y-1 py-4 text-sm/6 sm:grid-cols-3">
          <div>
            <div className="flex items-center gap-2 font-medium text-zinc-950 dark:text-white">
              {r.label}
              {r.removed && <RemovedBadge />}
            </div>
            <Code>{r.key}</Code>
          </div>
          <div className="text-zinc-500 sm:col-span-2 dark:text-zinc-400">
            {r.removed && (
              <p className="text-amber-700 dark:text-amber-400">
                The app no longer has this role. People who have it keep it.
              </p>
            )}
            {r.permissions.map((p) => (
              <p key={p}>{p}</p>
            ))}
          </div>
        </li>
      ))}
    </ul>
  )
}

interface Draft {
  // Tells rows apart while their keys are still being typed.
  row: string
  key: string
  label: string
  // One per line.
  permissions: string
  saved: boolean
}

function toDraft(r: Role): Draft {
  return {
    row: r.key,
    key: r.key,
    label: r.label,
    permissions: r.permissions.join('\n'),
    saved: true,
  }
}

function RoleEditor({ app, roles }: { app: AppSummary; roles: Role[] }) {
  const [drafts, setDrafts] = useState(() => roles.map(toDraft))
  const save = useMutation(AppService.method.setAppRoles, {
    onSuccess: async () => {
      await refreshAccess()
      flash.success('Roles saved')
    },
  })
  const changed = JSON.stringify(drafts) !== JSON.stringify(roles.map(toDraft))
  const edit = (row: string, change: Partial<Draft>) =>
    setDrafts((all) => all.map((d) => (d.row === row ? { ...d, ...change } : d)))

  function move(e: React.MouseEvent<HTMLElement>, from: number, to: number) {
    const button = e.currentTarget
    flushSync(() =>
      setDrafts((all) => {
        const next = [...all]
        next.splice(to, 0, ...next.splice(from, 1))
        return next
      }),
    )
    // Moving a row drops focus, and the button is disabled once it's at the end.
    const row = button.closest('li')
    const target = button.matches(':disabled')
      ? row?.querySelector<HTMLElement>('button:not(:disabled)')
      : button
    target?.focus()
  }

  return (
    <form
      className="mt-4"
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate({
          id: app.id,
          roles: drafts.map((d) => ({
            key: d.key.trim(),
            label: d.label.trim(),
            permissions: d.permissions
              .split('\n')
              .map((p) => p.trim())
              .filter(Boolean),
          })),
        })
      }}
    >
      <ol className="space-y-4">
        {drafts.map((d, i) => {
          const name = d.label || `role ${i + 1}`
          return (
            <li
              key={d.row}
              className="rounded-xl p-4 ring-1 ring-zinc-950/10 ring-inset dark:ring-white/10"
            >
              <div className="grid grid-cols-1 gap-6 sm:grid-cols-2">
                <Field>
                  <Label>Name</Label>
                  <Input
                    value={d.label}
                    onChange={(e) => edit(d.row, { label: e.target.value })}
                    placeholder="Editor"
                    required
                    maxLength={100}
                  />
                </Field>
                <Field>
                  <Label>Key</Label>
                  <Input
                    value={d.key}
                    onChange={(e) => edit(d.row, { key: e.target.value })}
                    placeholder="editor"
                    title={d.saved ? 'To change a key, remove the role and add another' : undefined}
                    readOnly={d.saved}
                    autoComplete="off"
                    spellCheck={false}
                    required
                  />
                  {!d.saved && <Description>What the app calls it.</Description>}
                </Field>
                <Field className="sm:col-span-2">
                  <Label>What it lets people do</Label>
                  <Textarea
                    rows={2}
                    value={d.permissions}
                    onChange={(e) => edit(d.row, { permissions: e.target.value })}
                    placeholder="Optional, one per line"
                  />
                </Field>
              </div>
              <div className="mt-4 flex justify-end gap-1">
                <Button
                  plain
                  aria-label={`Move ${name} up`}
                  disabled={i === 0}
                  onClick={(e: React.MouseEvent<HTMLElement>) => move(e, i, i - 1)}
                >
                  <ArrowUpIcon data-slot="icon" />
                </Button>
                <Button
                  plain
                  aria-label={`Move ${name} down`}
                  disabled={i === drafts.length - 1}
                  onClick={(e: React.MouseEvent<HTMLElement>) => move(e, i, i + 1)}
                >
                  <ArrowDownIcon data-slot="icon" />
                </Button>
                <Button
                  plain
                  aria-label={`Remove ${name}`}
                  onClick={() => setDrafts((all) => all.filter((x) => x.row !== d.row))}
                >
                  <TrashIcon data-slot="icon" />
                </Button>
              </div>
            </li>
          )
        })}
      </ol>
      <FormError error={save.error} className="mt-6" />
      <div className="mt-6 flex justify-between gap-3">
        <Button
          outline
          onClick={() =>
            setDrafts((all) => [
              ...all,
              { row: crypto.randomUUID(), key: '', label: '', permissions: '', saved: false },
            ])
          }
        >
          <PlusIcon data-slot="icon" />
          Add role
        </Button>
        <Button type="submit" disabled={!changed || save.isPending}>
          Save roles
        </Button>
      </div>
    </form>
  )
}

export function AppRolesTab({ app, settings }: { app: AppSummary; settings: GetAppResponse }) {
  const { roles, rolesSentAt } = settings
  const readOnly = app.internal || rolesSentAt !== undefined
  const current = roles.filter((r) => !r.removed)
  const removed = roles.filter((r) => r.removed)

  return (
    <section className="mt-10">
      <Subheading>Roles</Subheading>
      <Text className="mt-1">
        {app.internal ? (
          'This site’s own roles, from lowest to highest.'
        ) : rolesSentAt ? (
          <>
            The app sends these itself, from lowest to highest. Last sent <When at={rolesSentAt} />.
          </>
        ) : (
          'This app hasn’t sent any roles. If it can’t, type them in here, from lowest to highest.'
        )}
      </Text>
      {readOnly ? (
        <RoleList roles={roles} />
      ) : (
        <>
          <RoleEditor key={JSON.stringify(current.map(toDraft))} app={app} roles={current} />
          {removed.length > 0 && (
            <div className="mt-10">
              <Subheading>Removed roles</Subheading>
              <RoleList roles={removed} />
            </div>
          )}
        </>
      )}
    </section>
  )
}
