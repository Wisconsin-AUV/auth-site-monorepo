import * as Headless from '@headlessui/react'
import { XMarkIcon } from '@heroicons/react/16/solid'
import { Description, Field, LabelRow } from '@wisconsin-auv/ui/Fieldset'
import { clsx } from 'clsx'
import { useEffect, useRef } from 'react'
import { looksLikeEmail, parseEmails } from '@/lib/emails'
import { plural } from '@/lib/format'
import type { EmailList } from './useEmailList'

function problem(bad: string[]) {
  if (bad.length === 1) return `“${bad[0]}” doesn’t look right. Click it to fix it.`
  if (bad.length > 1) return `${bad.length} of these don’t look right. Click one to fix it.`
  return undefined
}

function Chip({
  email,
  onEdit,
  onRemove,
}: {
  email: string
  onEdit: () => void
  onRemove: () => void
}) {
  const focus =
    'focus:not-data-focus:outline-hidden data-focus:outline-2 data-focus:outline-blue-500'
  return (
    <li
      className={clsx(
        'flex max-w-full min-w-0 items-center rounded-md text-sm/6 sm:text-xs/6',
        looksLikeEmail(email)
          ? 'bg-zinc-950/5 text-zinc-950 dark:bg-white/10 dark:text-white'
          : 'bg-red-500/15 text-red-700 dark:bg-red-500/20 dark:text-red-400',
      )}
    >
      <Headless.Button
        onClick={onEdit}
        aria-label={`Edit ${email}`}
        className={clsx(focus, 'min-w-0 cursor-text truncate rounded-l-md pl-2')}
      >
        {email}
      </Headless.Button>
      <Headless.Button
        onClick={onRemove}
        aria-label={`Remove ${email}`}
        className={clsx(
          focus,
          'flex h-6 w-6 shrink-0 items-center justify-center rounded-r-md opacity-50 data-focus:opacity-100 data-hover:opacity-100',
        )}
      >
        <XMarkIcon className="size-3.5" aria-hidden="true" />
      </Headless.Button>
    </li>
  )
}

// These are other people's emails, but password managers see a login field and
// ignore autoComplete="off". Each one has its own way to opt out.
const noPasswordManagers = {
  'data-bwignore': true, // Bitwarden
  'data-1p-ignore': true, // 1Password
  'data-lpignore': true, // LastPass
  'data-protonpass-ignore': true, // Proton Pass
  'data-form-type': 'other', // Dashlane
}

// A box for a few emails or a long pasted list. Each one becomes a chip that can
// be removed, or clicked to fix.
export function EmailsField({
  label,
  description,
  emails,
  tooMany,
  disabled,
  tall = false,
}: {
  label: string
  description?: string
  emails: EmailList
  // Shown when the list is over its limit.
  tooMany?: string
  disabled?: boolean
  // For when the emails are the only thing being asked for.
  tall?: boolean
}) {
  const box = useRef<HTMLDivElement>(null)
  const input = useRef<HTMLInputElement>(null)
  const { added, draft } = emails
  // Typos go first, where a list long enough to scroll can't hide them.
  const bad = added.filter((e) => !looksLikeEmail(e))
  const chips = [...bad, ...added.filter(looksLikeEmail)]

  useEffect(() => {
    if (added.length === 0) return
    box.current?.scrollTo?.({ top: bad.length > 0 ? 0 : box.current.scrollHeight })
  }, [added.length, bad.length])

  return (
    <Field disabled={disabled} error={emails.tooMany ? tooMany : problem(bad)}>
      <LabelRow
        action={
          added.length > 1 &&
          !disabled && (
            <span className="text-sm/6 text-zinc-500 dark:text-zinc-400">
              {plural(added.length, 'email')}
              {' · '}
              <button
                type="button"
                className="font-medium text-zinc-950 hover:underline dark:text-white"
                onClick={() => {
                  emails.clear()
                  input.current?.focus()
                }}
              >
                Clear
              </button>
            </span>
          )
        }
      >
        {label}
      </LabelRow>
      {description && <Description>{description}</Description>}
      <div
        ref={box}
        role="presentation"
        data-slot="control"
        // The box looks like one big input, so a click anywhere should type in it.
        onMouseDown={(e) => {
          if (e.target instanceof Element && !e.target.closest('button, input')) {
            e.preventDefault()
            input.current?.focus()
          }
        }}
        className={clsx(
          'max-h-52 cursor-text overflow-y-auto rounded-lg border border-zinc-950/10 bg-white p-[calc(--spacing(1.5)-1px)] shadow-sm hover:border-zinc-950/20',
          'dark:border-white/10 dark:bg-white/5 dark:shadow-none dark:hover:border-white/20',
          'has-[input:focus]:ring-2 has-[input:focus]:ring-blue-500 has-[input:focus]:ring-inset',
          'has-[input:disabled]:opacity-50',
          tall && 'min-h-32',
        )}
      >
        <ul className="flex flex-wrap gap-1.5">
          {chips.map((email) => (
            <Chip
              key={email}
              email={email}
              onEdit={() => {
                emails.edit(email)
                input.current?.focus()
              }}
              onRemove={() => {
                emails.remove([email])
                input.current?.focus()
              }}
            />
          ))}
          <li className="min-w-40 flex-1">
            <Headless.Input
              ref={input}
              data-autofocus={tall || undefined}
              value={draft}
              inputMode="email"
              autoComplete="off"
              {...noPasswordManagers}
              autoCapitalize="none"
              spellCheck={false}
              placeholder={added.length === 0 ? 'flagg@wisc.edu, giddey@wisc.edu' : 'Add another'}
              className="block w-full bg-transparent px-1.5 text-base/6 text-zinc-950 placeholder:text-zinc-500 focus:outline-hidden sm:text-sm/6 dark:text-white"
              onChange={(e) => {
                const text = e.target.value
                if (/[\s,;]/.test(text)) emails.add(text)
                else emails.setDraft(text)
              }}
              onPaste={(e) => {
                // A one-line input drops the line breaks between pasted emails.
                const text = e.clipboardData.getData('text')
                if (parseEmails(text).some(looksLikeEmail)) {
                  e.preventDefault()
                  emails.add(`${draft} ${text}`)
                }
              }}
              onKeyDown={(e) => {
                if (e.key === 'Enter' && draft) {
                  e.preventDefault()
                  emails.add(draft)
                }
                const last = chips.at(-1)
                if (e.key === 'Backspace' && !draft && last) {
                  e.preventDefault()
                  emails.edit(last)
                }
              }}
            />
          </li>
        </ul>
      </div>
    </Field>
  )
}
