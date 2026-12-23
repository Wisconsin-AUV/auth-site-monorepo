import * as Headless from '@headlessui/react'
import { clsx } from 'clsx'

// Shows every choice at once, for when there are only a few short ones. SegmentedTabs looks the same,
// but switches what's on the page.
export function SegmentedChoice({
  label,
  choices,
  value,
  onChange,
}: {
  label: string
  choices: readonly { value: string; label: string }[]
  value: string
  onChange: (value: string) => void
}) {
  const at = choices.findIndex((c) => c.value === value)
  return (
    <Headless.RadioGroup
      aria-label={label}
      value={value}
      onChange={onChange}
      className="relative grid auto-cols-fr grid-flow-col rounded-lg bg-zinc-950/5 p-0.5 dark:bg-white/5"
    >
      {at >= 0 && (
        <span
          aria-hidden
          className="absolute inset-y-0.5 left-0.5 rounded-md bg-white shadow-sm ring-1 ring-zinc-950/5 transition-transform duration-200 ease-[cubic-bezier(0.23,1,0.32,1)] motion-reduce:transition-none dark:bg-zinc-700 dark:ring-white/10 forced-colors:bg-[Highlight]"
          style={{
            width: `calc((100% - 0.25rem) / ${choices.length})`,
            transform: `translateX(${at * 100}%)`,
          }}
        />
      )}
      {choices.map((c) => (
        <Headless.Radio
          key={c.value}
          value={c.value}
          className={clsx(
            'relative cursor-default truncate rounded-md px-2 py-2 text-center text-base/6 font-medium sm:py-1 sm:text-sm/6',
            'text-zinc-500 data-checked:text-zinc-950 data-hover:text-zinc-950 dark:text-zinc-400 dark:data-checked:text-white dark:data-hover:text-white',
            'outline-blue-500 focus:not-data-focus:outline-hidden data-focus:outline-2',
          )}
        >
          {c.label}
        </Headless.Radio>
      ))}
    </Headless.RadioGroup>
  )
}
