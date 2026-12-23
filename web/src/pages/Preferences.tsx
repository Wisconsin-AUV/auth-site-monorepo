import * as Headless from '@headlessui/react'
import { useMutation, useQuery } from '@connectrpc/connect-query'
import { ComputerDesktopIcon, MoonIcon, SunIcon } from '@heroicons/react/20/solid'
import { clsx } from 'clsx'
import { useState } from 'react'
import { card, Row, Rows } from '@/components/Rows'
import { QueryError } from '@/components/ui/Callout'
import { Input } from '@/components/ui/Input'
import { Listbox, ListboxLabel, ListboxOption } from '@/components/ui/Listbox'
import { Switch } from '@/components/ui/Switch'
import { FieldType } from '@/gen/wisconsinauv/auth/v1/attribute_pb'
import { PreferenceService, type MyPreference } from '@/gen/wisconsinauv/auth/v1/preference_pb'
import { refreshSession, useSession } from '@/lib/auth'
import { flash } from '@/lib/flash'
import { invalidateService } from '@/lib/queryClient'
import { showTheme, type Theme } from '@/lib/theme'

const themes = [
  { value: 'auto', label: 'Auto', icon: ComputerDesktopIcon },
  { value: 'light', label: 'Light', icon: SunIcon },
  { value: 'dark', label: 'Dark', icon: MoonIcon },
] as const

function Preview({ dark, className }: { dark?: boolean; className?: string }) {
  return (
    <span
      className={clsx(
        className,
        'absolute inset-0 flex items-end pt-4 pl-4 sm:pt-5 sm:pl-6',
        dark ? 'bg-zinc-950' : 'bg-zinc-200',
      )}
    >
      <span
        className={clsx(
          'flex h-full w-full flex-col gap-1.5 rounded-tl-lg p-2.5 ring-1 sm:gap-2 sm:p-3',
          dark ? 'bg-zinc-800 ring-white/10' : 'bg-white ring-zinc-950/10',
        )}
      >
        <span className={clsx('h-1.5 w-1/2 rounded-full', dark ? 'bg-zinc-300' : 'bg-zinc-700')} />
        <span className={clsx('h-1.5 w-4/5 rounded-full', dark ? 'bg-zinc-600' : 'bg-zinc-300')} />
        <span className={clsx('h-1.5 w-2/3 rounded-full', dark ? 'bg-zinc-600' : 'bg-zinc-300')} />
      </span>
    </span>
  )
}

function ThemePicker() {
  const saved = (useSession().data?.theme || 'auto') as Theme
  const save = useMutation(PreferenceService.method.setMyPreference, {
    onSuccess: () => refreshSession(),
    onError: (err) => {
      showTheme(saved)
      flash.error('Could not save the theme', err)
    },
  })
  const value = save.isPending ? (save.variables.value as Theme) : saved
  return (
    <Headless.RadioGroup
      aria-label="Theme"
      value={value}
      onChange={(theme: Theme) => {
        showTheme(theme)
        save.mutate({ key: 'theme', value: theme })
      }}
      className={`${card} grid grid-cols-3 gap-3 p-4 sm:gap-5 sm:p-5`}
    >
      {themes.map(({ value, label, icon: Icon }) => (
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
              'outline-offset-2 outline-blue-500 group-data-checked:outline-2 group-data-focus:outline-3',
              'group-data-hover:ring-zinc-950/25 dark:group-data-hover:ring-white/30',
            )}
          >
            <Preview dark={value === 'dark'} />
            {value === 'auto' && (
              <Preview dark className="[clip-path:polygon(100%_0,100%_100%,0_100%)]" />
            )}
          </span>
          <span className="mt-2.5 flex items-center justify-center gap-1.5 text-sm/6 text-zinc-500 group-data-checked:font-medium group-data-checked:text-zinc-950 dark:text-zinc-400 dark:group-data-checked:text-white">
            <Icon aria-hidden className="size-4 fill-current" />
            {label}
          </span>
        </Headless.Radio>
      ))}
    </Headless.RadioGroup>
  )
}

const inputTypes: Partial<Record<FieldType, string>> = {
  [FieldType.NUMBER]: 'number',
  [FieldType.DATE]: 'date',
}

// Saves when someone leaves it, since there's no form around it.
function TypedValue({
  label,
  type,
  value,
  onSave,
}: {
  label: string
  type: FieldType
  value: string
  onSave: (value: string) => void
}) {
  const [text, setText] = useState(value)
  return (
    <Input
      aria-label={label}
      type={inputTypes[type] ?? 'text'}
      step={type === FieldType.NUMBER ? 'any' : undefined}
      maxLength={500}
      value={text}
      onChange={(e) => setText(e.target.value)}
      onKeyDown={(e) => {
        if (e.key === 'Enter') e.currentTarget.blur()
      }}
      onBlur={() => {
        if (text.trim() !== value) onSave(text.trim())
      }}
    />
  )
}

function names(apps: MyPreference['apps']) {
  return new Intl.ListFormat(undefined, { type: 'conjunction' }).format(apps.map((a) => a.name))
}

function SharedPreference({ mine }: { mine: MyPreference }) {
  const { preference: p, apps } = mine
  const save = useMutation(PreferenceService.method.setMyPreference, {
    onSuccess: () => invalidateService(PreferenceService),
    onError: (err) => flash.error(`Could not save ${p?.label}`, err),
  })
  if (!p) return null
  const saved = mine.value || p.defaultValue
  const value = save.isPending ? (save.variables.value ?? '') : saved
  const set = (next: string) => save.mutate({ key: p.key, value: next })
  return (
    <Row
      title={p.label}
      detail={`Used by ${names(apps)}`}
      action={
        p.type === FieldType.BOOLEAN ? (
          <Switch
            aria-label={p.label}
            checked={value === 'true'}
            onChange={(on) => set(String(on))}
          />
        ) : (
          <div className="w-40 shrink-0 sm:w-48">
            {p.type === FieldType.CHOICE ? (
              <Listbox aria-label={p.label} value={value} onChange={set} placeholder="Not set">
                {p.choices.map((c) => (
                  <ListboxOption key={c.value} value={c.value}>
                    <ListboxLabel>{c.label}</ListboxLabel>
                  </ListboxOption>
                ))}
              </Listbox>
            ) : (
              // A new value from the API starts it over.
              <TypedValue key={saved} label={p.label} type={p.type} value={saved} onSave={set} />
            )}
          </div>
        )
      }
    />
  )
}

export function Preferences() {
  const { data, error } = useQuery(PreferenceService.method.listMyPreferences, {})
  const shared = data?.preferences.filter((p) => p.preference?.key !== 'theme') ?? []
  return (
    <div className="space-y-4">
      <ThemePicker />
      {error && <QueryError title="Could not load your other preferences" error={error} />}
      {shared.length > 0 && (
        <Rows label="Preferences">
          {shared.map((p) => (
            <SharedPreference key={p.preference?.key} mine={p} />
          ))}
        </Rows>
      )}
    </div>
  )
}
