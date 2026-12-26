import { useMutation, useQuery } from '@connectrpc/connect-query'
import * as Headless from '@headlessui/react'
import { ArrowRightIcon } from '@heroicons/react/20/solid'
import { Badge } from '@wisconsin-auv/ui/Badge'
import { Button } from '@wisconsin-auv/ui/Button'
import { FormError, QueryError } from '@wisconsin-auv/ui/Callout'
import { Checkbox } from '@wisconsin-auv/ui/Checkbox'
import { Description, Label } from '@wisconsin-auv/ui/Fieldset'
import LoadingSpinner from '@wisconsin-auv/ui/LoadingSpinner'
import { Switch } from '@wisconsin-auv/ui/Switch'
import { Text } from '@wisconsin-auv/ui/Text'
import { clsx } from 'clsx'
import { useId, useState } from 'react'
import { useSearchParams } from 'react-router'
import type { Role } from '@/gen/wisconsinauv/auth/v1/access_pb'
import { TestAccountService } from '@/gen/wisconsinauv/auth/v1/test_account_pb'
import { refreshSession, waitingRequest } from '@/lib/auth'
import { plural } from '@/lib/format'

type Choice = { id: string; label: string; about: string; allowed: boolean; roleKeys: string[] }

// Shades an edge while there's more past it. The first two layers scroll with the
// list and cover the shade, which doesn't, once that edge is reached. The bottom
// shade is a pixel up, since a list of a fractional height isn't covered to its end.
const scrollShadows = clsx(
  '[--shade:rgb(0_0_0/0.14)] dark:[--shade:rgb(255_255_255/0.16)]',
  'bg-[linear-gradient(var(--panel)_30%,transparent),linear-gradient(transparent,var(--panel)_70%),linear-gradient(var(--shade),transparent),linear-gradient(transparent,var(--shade))]',
  '[background-attachment:local,local,scroll,scroll] bg-no-repeat',
  '[background-position:top,bottom,top,0_calc(100%-1px)] [background-size:100%_2.5rem,100%_2.5rem,100%_0.75rem,100%_0.75rem]',
)

// Signs developers in with any role of the app they came from. Only for
// instances on localhost.
export function TestAccounts() {
  const [params] = useSearchParams()
  const requestId = waitingRequest(params)
  const { data, error } = useQuery(TestAccountService.method.listTestRoles, { requestId })
  const [picked, setPicked] = useState<string[]>([])
  const [newPerson, setNewPerson] = useState(false)
  const [pending, setPending] = useState('')
  const signIn = useMutation(TestAccountService.method.signInAsTestAccount, {
    onSuccess: () => refreshSession(),
    onSettled: () => setPending(''),
  })
  const titleId = useId()

  if (error) return <QueryError title="We couldn’t load the test accounts" error={error} />
  if (!data?.app) return null
  const { app, roles } = data

  function choose({ id, allowed, roleKeys }: Pick<Choice, 'id' | 'allowed' | 'roleKeys'>) {
    setPending(id)
    signIn.mutate({ requestId, access: { allowed, roleKeys }, newPerson })
  }

  const choices: Choice[] = roles.map((r) => ({
    id: `role ${r.key}`,
    label: r.label,
    about: describe(r),
    allowed: true,
    roleKeys: [r.key],
  }))
  // Everyone has a role on this site, so going without one only makes sense in
  // other apps.
  if (!app.internal) {
    choices.push(
      { id: 'none', label: 'No role', about: `Can open ${app.name}`, allowed: true, roleKeys: [] },
      {
        id: 'kept out',
        label: 'No access',
        about: `Can’t open ${app.name}`,
        allowed: false,
        roleKeys: [],
      },
    )
  }
  const canCombine = !app.internal && roles.length > 1

  return (
    <section
      aria-labelledby={titleId}
      className="flex min-h-0 flex-col rounded-xl border border-dashed border-zinc-950/20 bg-(--panel) [--panel:var(--color-zinc-50)] dark:border-white/20 dark:[--panel:color-mix(in_oklab,var(--color-zinc-950)_40%,var(--color-zinc-900))]"
    >
      <header className="space-y-1 px-5 pt-4 pb-3">
        <div className="flex items-center justify-between gap-3">
          <h2
            id={titleId}
            className="text-base/6 font-semibold text-zinc-950 sm:text-sm/6 dark:text-white"
          >
            Test accounts
          </h2>
          <Badge color="amber">Localhost only</Badge>
        </div>
        <Text>
          {app.internal ? 'Sign in without a password.' : `Open ${app.name} without a password.`}
        </Text>
      </header>

      {signIn.error && (
        <FormError title="We couldn’t sign you in" error={signIn.error} className="px-5 pb-3" />
      )}
      {roles.length === 0 && (
        <Text className="px-5 pb-3">
          {app.name} has no roles yet. If it sends its own, start it and reload this page.
        </Text>
      )}

      {/* Sideways padding is inside, so focus rings aren't cut off. */}
      <ul
        className={clsx(
          'min-h-0 space-y-1 overflow-y-auto px-2 pt-0.5',
          canCombine ? 'pb-0.5' : 'pb-3',
          scrollShadows,
        )}
      >
        {choices.map((c) => (
          <li key={c.id} className="flex">
            {canCombine &&
              (c.roleKeys.length > 0 ? (
                // Padded to the row's height, since missing it signs you in.
                <Checkbox
                  aria-label={c.label}
                  className="shrink-0 pt-3 pr-2 pl-3"
                  disabled={signIn.isPending}
                  checked={c.roleKeys.every((k) => picked.includes(k))}
                  onChange={(on) =>
                    setPicked((p) =>
                      on ? [...p, ...c.roleKeys] : p.filter((k) => !c.roleKeys.includes(k)),
                    )
                  }
                />
              ) : (
                <span className="w-9.5 shrink-0 sm:w-9" />
              ))}
            <ChoiceButton
              choice={c}
              busy={pending === c.id}
              disabled={signIn.isPending}
              onClick={() => choose(c)}
            />
          </li>
        ))}
      </ul>

      {/* As tall as the button, so ticking a role moves nothing. */}
      {canCombine && (
        <div className="mx-5 my-3 flex min-h-11 items-center sm:min-h-9">
          {picked.length === 0 ? (
            <Text className="text-sm/5 sm:text-xs/5">
              Tick roles to sign in with more than one.
            </Text>
          ) : (
            <Button
              className="w-full"
              disabled={signIn.isPending}
              onClick={() => choose({ id: 'several', allowed: true, roleKeys: picked })}
            >
              {pending === 'several' ? (
                <>
                  <LoadingSpinner className="my-1 size-4" />
                  <span className="sr-only">Signing in</span>
                </>
              ) : (
                `Sign in with ${plural(picked.length, 'role')}`
              )}
            </Button>
          )}
        </div>
      )}

      <Headless.Field className="flex items-center justify-between gap-4 border-t border-zinc-950/10 px-5 py-4 dark:border-white/10">
        <span className="min-w-0">
          <Label className="block font-medium">Random player</Label>
          <Description className="text-sm/5 sm:text-xs/5">
            {app.internal
              ? 'Someone who hasn’t signed in before'
              : `Someone ${app.name} hasn’t seen before`}
          </Description>
        </span>
        <Switch checked={newPerson} onChange={setNewPerson} />
      </Headless.Field>
    </section>
  )
}

function describe(role: Role): string {
  return role.permissions.join(' · ')
}

function ChoiceButton({
  choice,
  busy,
  disabled,
  onClick,
}: {
  choice: Choice
  busy: boolean
  disabled: boolean
  onClick: () => void
}) {
  const aboutId = useId()
  return (
    <Headless.Button
      onClick={onClick}
      disabled={disabled}
      aria-label={`Sign in as ${choice.label}`}
      aria-describedby={choice.about ? aboutId : undefined}
      className={clsx(
        'group flex min-w-0 flex-1 cursor-default items-center gap-3 rounded-lg px-3 py-2 text-left',
        'data-active:bg-zinc-950/5 data-hover:bg-zinc-950/5 dark:data-active:bg-white/5 dark:data-hover:bg-white/5',
        'focus:not-data-focus:outline-hidden data-focus:outline-2 data-focus:-outline-offset-1 data-focus:outline-blue-500',
        !busy && 'data-disabled:opacity-50',
      )}
    >
      <span className="min-w-0 flex-1">
        <span className="block text-base/6 font-medium text-zinc-950 sm:text-sm/6 dark:text-white">
          {choice.label}
        </span>
        {choice.about && (
          <span
            id={aboutId}
            className="line-clamp-2 text-sm/5 text-zinc-500 sm:text-xs/5 dark:text-zinc-400"
          >
            {choice.about}
          </span>
        )}
      </span>
      {busy ? (
        <LoadingSpinner className="size-4 shrink-0" />
      ) : (
        <ArrowRightIcon
          aria-hidden="true"
          className="size-4 shrink-0 text-zinc-400 group-data-hover:text-zinc-950 dark:text-zinc-500 dark:group-data-hover:text-white"
        />
      )}
    </Headless.Button>
  )
}
