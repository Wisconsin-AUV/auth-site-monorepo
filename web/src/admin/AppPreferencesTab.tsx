import { Badge } from '@/components/ui/Badge'
import { Subheading } from '@/components/ui/Heading'
import { Code, Text } from '@/components/ui/Text'
import type { GetAppResponse } from '@/gen/wisconsinauv/auth/v1/app_pb'
import { FieldType } from '@/gen/wisconsinauv/auth/v1/attribute_pb'
import type { Preference } from '@/gen/wisconsinauv/auth/v1/preference_pb'
import { typeLabels } from './attributes'

const yesOrNo: Record<string, string> = { true: 'yes', false: 'no' }

function Values({ preference: p }: { preference: Preference }) {
  if (p.type === FieldType.CHOICE) {
    return p.choices.map((c) => (
      <Badge key={c.value} color={c.value === p.defaultValue ? 'sky' : 'zinc'}>
        {c.label}
        {c.value === p.defaultValue && ' (default)'}
      </Badge>
    ))
  }
  const byDefault = p.type === FieldType.BOOLEAN ? yesOrNo[p.defaultValue] : p.defaultValue
  return (
    <span className="text-zinc-500 dark:text-zinc-400">
      {typeLabels[p.type]}
      {byDefault && `, ${byDefault} by default`}
    </span>
  )
}

export function AppPreferencesTab({ settings }: { settings: GetAppResponse }) {
  const { preferences } = settings
  return (
    <section className="mt-10">
      <Subheading>Preferences</Subheading>
      <Text className="mt-1">
        The app sends the settings it shares with other apps. People change them in any of those
        apps, or on their account page. Every app also gets their theme.
      </Text>
      {preferences.length === 0 ? (
        <p className="py-10 text-center text-sm/6 text-zinc-500 dark:text-zinc-400">
          The app only uses the theme
        </p>
      ) : (
        <ul className="mt-4 divide-y divide-zinc-950/5 border-y border-zinc-950/5 dark:divide-white/5 dark:border-white/5">
          {preferences.map((p) => (
            <li key={p.key} className="grid gap-x-8 gap-y-1 py-4 text-sm/6 sm:grid-cols-3">
              <div>
                <div className="font-medium text-zinc-950 dark:text-white">{p.label}</div>
                <Code>{p.key}</Code>
              </div>
              <div className="flex flex-wrap items-center gap-1.5 sm:col-span-2">
                <Values preference={p} />
              </div>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
