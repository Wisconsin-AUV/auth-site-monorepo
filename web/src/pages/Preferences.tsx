import * as Headless from '@headlessui/react'
import { useMutation, useQuery } from '@connectrpc/connect-query'
import { CheckIcon } from '@heroicons/react/16/solid'
import { QueryError } from '@wisconsin-auv/ui/Callout'
import { Input } from '@wisconsin-auv/ui/Input'
import { Listbox, ListboxLabel, ListboxOption } from '@wisconsin-auv/ui/Listbox'
import { Row, Rows } from '@wisconsin-auv/ui/Rows'
import { SegmentedChoice } from '@wisconsin-auv/ui/SegmentedChoice'
import { Switch } from '@wisconsin-auv/ui/Switch'
import { flash } from '@wisconsin-auv/ui/flash'
import { clsx } from 'clsx'
import { useRef, useState } from 'react'
import { AppIcon } from '@/components/AppIcon'
import type { AppSummary } from '@/gen/wisconsinauv/auth/v1/access_pb'
import { FieldType } from '@/gen/wisconsinauv/auth/v1/attribute_pb'
import {
  PreferenceService,
  type MyPreference,
  type Preference,
} from '@/gen/wisconsinauv/auth/v1/preference_pb'
import { refreshSession, setSessionTheme, useSession } from '@/lib/auth'
import { invalidateService } from '@/lib/queryClient'
import { changeTheme, type Theme, useDeviceIsDark } from '@/lib/theme'

// There's no Save button here, so each row says when its change went through. A new submittedAt
// starts the fade over.
function Saved({ save }: { save: { isSuccess: boolean; submittedAt: number } }) {
  return (
    <output>
      {save.isSuccess && (
        <span
          key={save.submittedAt}
          className="animate-saved flex items-center gap-1 text-sm/6 font-normal text-emerald-700 sm:text-xs/6 dark:text-emerald-400"
        >
          <CheckIcon aria-hidden className="size-4" />
          Saved
        </span>
      )}
    </output>
  )
}

const themes: { value: Theme; label: string; short?: string }[] = [
  { value: 'auto', label: 'System preference', short: 'System' },
  { value: 'light', label: 'Light' },
  { value: 'dark', label: 'Dark' },
]

// This page, made small.
function Preview({ dark, className }: { dark?: boolean; className?: string }) {
  const strong = dark ? 'bg-zinc-200' : 'bg-zinc-800'
  const faint = dark ? 'bg-zinc-600' : 'bg-zinc-300'
  const edge = dark ? 'ring-white/10' : 'ring-zinc-950/10'
  return (
    <span
      className={clsx(
        className,
        'absolute inset-0 flex flex-col px-1.5',
        dark ? 'bg-zinc-950' : 'bg-zinc-200',
      )}
    >
      <span className="flex h-3.5 shrink-0 items-center justify-between px-0.5">
        <span className={clsx('h-[3px] w-5 rounded-full', strong)} />
        <span className="size-1.5 rounded-full bg-sky-400" />
      </span>
      <span
        className={clsx(
          'flex flex-1 flex-col gap-1.5 rounded-t-[5px] px-3 pt-2.5 ring-1',
          edge,
          dark ? 'bg-zinc-900' : 'bg-white',
        )}
      >
        <span className={clsx('h-1 w-2/5 rounded-full', strong)} />
        <span className={clsx('flex flex-1 flex-col gap-2 rounded-t-[4px] p-2 ring-1', edge)}>
          {['w-3/5', 'w-2/5'].map((width) => (
            <span key={width} className="flex items-center justify-between">
              <span className={clsx('h-[3px] rounded-full', width, faint)} />
              <span className={clsx('h-1.5 w-3 rounded-full', faint)} />
            </span>
          ))}
        </span>
      </span>
    </span>
  )
}

function ThemePreference() {
  const saved = (useSession().data?.theme || 'auto') as Theme
  const deviceIsDark = useDeviceIsDark()
  const latest = useRef<string>(undefined)
  const save = useMutation(PreferenceService.method.setMyPreference, {
    // One at a time, so that the last pick is the one that stays.
    scope: { id: 'theme' },
    // An earlier pick would undo the latest one.
    onSuccess: (_, { value = '' }) => {
      if (value === latest.current) setSessionTheme(value)
    },
    onError: (err, { value }) => {
      if (value !== latest.current) return
      changeTheme(saved)
      flash.error('Could not save the theme', err)
      // One of the picks before it may have been saved.
      void refreshSession()
    },
  })
  const picked = save.isPending ? (save.variables.value as Theme) : saved
  const detail = {
    auto: `Same as your device, ${deviceIsDark ? 'dark' : 'light'} right now.`,
    light: 'Always light.',
    dark: 'Always dark.',
  }
  return (
    <Row
      stacked
      title={
        <>
          Theme
          <Saved save={save} />
        </>
      }
      detail={detail[picked]}
      action={
        <Headless.RadioGroup
          aria-label="Theme"
          value={picked}
          onChange={(theme: Theme) => {
            latest.current = theme
            changeTheme(theme)
            save.mutate({ key: 'theme', value: theme })
          }}
          className="grid grid-cols-3 gap-3 max-sm:mt-1 sm:w-90 sm:shrink-0 sm:gap-4"
        >
          {themes.map(({ value, label, short = label }) => (
            <Headless.Radio
              key={value}
              value={value}
              aria-label={label}
              className="group cursor-default focus:outline-hidden"
            >
              <span
                aria-hidden
                className={clsx(
                  'relative block aspect-8/5 overflow-hidden rounded-lg ring-1 ring-zinc-950/10 dark:ring-white/15',
                  'group-data-hover:ring-zinc-950/30 dark:group-data-hover:ring-white/40',
                  'transition-transform duration-150 ease-out group-active:scale-97 motion-reduce:transition-none',
                  'outline-offset-2 outline-zinc-950 group-data-checked:outline-2 dark:outline-white',
                  'group-data-focus:outline-2 group-data-focus:outline-blue-500 dark:group-data-focus:outline-blue-500',
                )}
              >
                <Preview dark={value === 'dark'} />
                {value === 'auto' && (
                  <Preview dark className="[clip-path:polygon(60%_0,100%_0,100%_100%,40%_100%)]" />
                )}
              </span>
              <span className="mt-2 block text-center text-sm/5 text-zinc-500 group-data-checked:font-medium group-data-checked:text-zinc-950 group-data-hover:text-zinc-950 sm:text-xs/5 dark:text-zinc-400 dark:group-data-checked:text-white dark:group-data-hover:text-white">
                <span className="sm:hidden">{short}</span>
                <span className="max-sm:hidden">{label}</span>
              </span>
            </Headless.Radio>
          ))}
        </Headless.RadioGroup>
      }
    />
  )
}

function UsedBy({ apps }: { apps: AppSummary[] }) {
  const names = new Intl.ListFormat(undefined, { type: 'conjunction' }).format(
    apps.map((a) => a.name),
  )
  return (
    <>
      <span className="sr-only">Used by {names}</span>
      <span aria-hidden className="mt-0.5 flex flex-wrap gap-x-3 gap-y-0.5">
        {apps.map((a) => (
          <span key={a.id} className="flex min-w-0 items-center gap-1.5">
            <AppIcon app={a} className="size-4 text-[0.625rem]" />
            <span className="truncate">{a.name}</span>
          </span>
        ))}
      </span>
    </>
  )
}

const inputTypes: Partial<Record<FieldType, string>> = {
  [FieldType.NUMBER]: 'number',
  [FieldType.DATE]: 'date',
}

// Saves on Enter or when someone leaves it. Emptying it goes back to the default.
function TypedValue({
  preference: p,
  saved,
  value,
  failed,
  onSave,
}: {
  preference: Preference
  saved: string
  // What's being saved, or saved if nothing is.
  value: string
  failed: boolean
  onSave: (value: string) => void
}) {
  const [text, setText] = useState(saved)
  const [shown, setShown] = useState(saved)
  if (saved !== shown) {
    setShown(saved)
    setText(saved)
  }
  const commit = () => {
    const next = text.trim()
    setText(next || p.defaultValue)
    if ((next || p.defaultValue) !== value) onSave(next)
  }
  return (
    <Input
      aria-label={p.label}
      type={inputTypes[p.type] ?? 'text'}
      step={p.type === FieldType.NUMBER ? 'any' : undefined}
      maxLength={500}
      placeholder={p.defaultValue || 'Not set'}
      invalid={failed && text !== saved}
      value={text}
      onChange={(e) => setText(e.target.value)}
      onKeyDown={(e) => {
        if (e.key === 'Enter') commit()
        if (e.key === 'Escape') setText(saved)
      }}
      onBlur={commit}
    />
  )
}

// Whether the choices are few and short enough to sit side by side without being cut off.
function fitsSideBySide({ choices }: Preference) {
  const longest = Math.max(...choices.map((c) => c.label.length))
  return choices.length <= 3 && choices.length * longest <= 24
}

function ChoiceValue({
  preference: p,
  value,
  onSave,
}: {
  preference: Preference
  value: string
  onSave: (value: string) => void
}) {
  if (fitsSideBySide(p)) {
    return <SegmentedChoice label={p.label} choices={p.choices} value={value} onChange={onSave} />
  }
  return (
    <Listbox
      aria-label={p.label}
      // It only shows the placeholder for null.
      value={value || null}
      onChange={(next) => next && onSave(next)}
      placeholder="Not set"
    >
      {p.choices.map((c) => (
        <ListboxOption key={c.value} value={c.value}>
          <ListboxLabel>{c.label}</ListboxLabel>
        </ListboxOption>
      ))}
    </Listbox>
  )
}

function SharedPreference({ preference: p, mine }: { preference: Preference; mine: MyPreference }) {
  const save = useMutation(PreferenceService.method.setMyPreference, {
    onSuccess: () => invalidateService(PreferenceService),
    onError: (err) => flash.error(`Could not save ${p.label}`, err),
  })
  const saved = mine.value || p.defaultValue
  const value = save.isPending ? save.variables.value || p.defaultValue : saved
  const set = (next: string) => save.mutate({ key: p.key, value: next })
  const isSwitch = p.type === FieldType.BOOLEAN
  return (
    <Row
      stacked={!isSwitch}
      title={
        <>
          {p.label}
          <Saved save={save} />
        </>
      }
      detail={<UsedBy apps={mine.apps} />}
      action={
        isSwitch ? (
          <Switch
            aria-label={p.label}
            checked={value === 'true'}
            onChange={(on) => set(String(on))}
          />
        ) : (
          <div className="sm:w-52 sm:shrink-0">
            {p.type === FieldType.CHOICE ? (
              <ChoiceValue preference={p} value={value} onSave={set} />
            ) : (
              <TypedValue
                preference={p}
                saved={saved}
                value={value}
                failed={save.isError}
                onSave={set}
              />
            )}
          </div>
        )
      }
    />
  )
}

export function Preferences() {
  const { data, error } = useQuery(PreferenceService.method.listMyPreferences, {})
  return (
    <div className="space-y-4">
      <Rows label="Preferences">
        <ThemePreference />
        {data?.preferences.map(
          (mine) =>
            mine.preference &&
            mine.preference.key !== 'theme' && (
              <SharedPreference
                key={mine.preference.key}
                preference={mine.preference}
                mine={mine}
              />
            ),
        )}
      </Rows>
      {error && <QueryError title="Could not load your other preferences" error={error} />}
    </div>
  )
}
