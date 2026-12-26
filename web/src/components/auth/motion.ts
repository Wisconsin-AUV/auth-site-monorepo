// How long a step's button spins before the next step shows, so it doesn't
// snap past before anyone sees it worked.
export const CONTINUE_MS = 350

export async function atLeastContinue<T>(work: Promise<T>): Promise<T> {
  const [result] = await Promise.all([work, new Promise((r) => setTimeout(r, CONTINUE_MS))])
  return result
}

// A slot opens with its content hidden, then the content fades in.
export const OPEN_S = 0.067
export const FADE_S = 0.117

// The margin takes back a closed slot's gap. That needs a flex column, since a
// grid keeps its gaps.
const closed = { height: 0, marginTop: '-1.5rem', opacity: 0, overflow: 'hidden' } as const

const open = (delay = 0) =>
  ({
    height: 'auto',
    marginTop: 0,
    opacity: 1,
    transitionEnd: { overflow: 'visible' },
    transition: {
      height: { delay, duration: OPEN_S, ease: 'easeOut' },
      marginTop: { delay, duration: OPEN_S, ease: 'easeOut' },
      opacity: { delay: delay + OPEN_S, duration: FADE_S, ease: 'linear' },
    },
  }) as const

const close = {
  ...closed,
  transition: {
    height: { duration: OPEN_S, ease: 'easeOut' },
    marginTop: { duration: OPEN_S, ease: 'easeOut' },
    opacity: { duration: 0 },
  },
} as const

// Leaves as it came: the field fades out, then the slot closes.
export const revealPassword = {
  initial: closed,
  animate: open(),
  exit: {
    ...closed,
    transition: {
      height: { delay: FADE_S, duration: OPEN_S, ease: 'easeOut' },
      marginTop: { delay: FADE_S, duration: OPEN_S, ease: 'easeOut' },
      opacity: { duration: FADE_S, ease: 'linear' },
    },
  },
} as const

// What the password takes the place of. It closes as the password's slot
// opens, and opens again as that slot closes.
export const besidePassword = {
  initial: closed,
  animate: open(FADE_S),
  exit: close,
} as const

// The same, for something that isn't in the form's own column.
export const besidePasswordNoGap = {
  initial: { ...closed, marginTop: 0 },
  animate: besidePassword.animate,
  exit: { ...close, marginTop: 0 },
} as const
