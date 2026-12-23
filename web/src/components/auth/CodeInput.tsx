import * as Headless from '@headlessui/react'
import { useShake } from '@wisconsin-auv/ui/useShake'
import { clsx } from 'clsx'
import { Fragment, useEffect, useState } from 'react'

export const CODE_LENGTH = 8

// Codes have no I, L, O, or U. The first three are read as the digit they look
// like.
function clean(typed: string) {
  return typed
    .toUpperCase()
    .replace(/[IL]/g, '1')
    .replace(/O/g, '0')
    .replace(/[^0-9A-Z]|U/g, '')
    .slice(0, CODE_LENGTH)
}

// One real input under the boxes, so typing, backspace, paste, and one-time
// code autofill all behave natively. The caret is held at the end, so the boxes
// fill in order.
export function CodeInput({
  value,
  onChange,
  shake = 0,
  inputRef,
}: {
  value: string
  onChange: (value: string) => void
  // Changing this shakes the boxes, red until it settles.
  shake?: number
  // Focused when the boxes appear. Leave it out if they aren't the main thing.
  inputRef?: React.RefObject<HTMLInputElement | null>
}) {
  const [focused, setFocused] = useState(false)
  const { scope, shaking } = useShake(shake)
  const active = Math.min(value.length, CODE_LENGTH - 1)

  useEffect(() => {
    inputRef?.current?.focus()
  }, [inputRef])

  function keepCaretAtEnd(input: HTMLInputElement) {
    const end = input.value.length
    if (input.selectionStart !== end || input.selectionEnd !== end) {
      input.setSelectionRange(end, end)
    }
  }

  return (
    <div
      ref={scope}
      data-slot="control"
      className="relative grid w-full grid-cols-[repeat(4,minmax(0,1fr))_auto_repeat(4,minmax(0,1fr))] items-center gap-1.5"
    >
      <Headless.Input
        ref={inputRef}
        name="code"
        value={value}
        onChange={(e) => onChange(clean(e.target.value))}
        onFocus={(e) => {
          setFocused(true)
          keepCaretAtEnd(e.currentTarget)
        }}
        onBlur={() => setFocused(false)}
        onSelect={(e) => keepCaretAtEnd(e.currentTarget)}
        autoCapitalize="characters"
        autoCorrect="off"
        autoComplete="one-time-code"
        spellCheck={false}
        required
        className="absolute inset-0 z-10 size-full cursor-text opacity-0"
      />
      {Array.from({ length: CODE_LENGTH }, (_, i) => {
        const current = focused && i === active
        return (
          <Fragment key={i}>
            {i === CODE_LENGTH / 2 && (
              <span aria-hidden className="text-xl font-semibold text-zinc-400 dark:text-zinc-500">
                -
              </span>
            )}
            <div
              aria-hidden
              className={clsx(
                'flex aspect-square items-center justify-center rounded-lg border bg-white text-xl font-semibold text-zinc-950 tabular-nums shadow-sm dark:bg-white/5 dark:text-white',
                shaking
                  ? 'border-red-500 ring-1 ring-red-500'
                  : current
                    ? 'border-blue-500 ring-1 ring-blue-500'
                    : 'border-zinc-950/10 dark:border-white/10',
              )}
            >
              {value[i] ??
                (current && (
                  <span className="animate-caret-blink h-6 w-px bg-zinc-950 dark:bg-white" />
                ))}
            </div>
          </Fragment>
        )
      })}
    </div>
  )
}
