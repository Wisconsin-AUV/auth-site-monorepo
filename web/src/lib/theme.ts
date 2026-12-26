import { useLayoutEffect, useSyncExternalStore } from 'react'
import { useSession } from './auth'

export type Theme = 'auto' | 'light' | 'dark'

// The API sets the same attribute on the page it sends, so this is for changes after that. See
// index.css.
export function showTheme(theme: string) {
  const { dataset } = document.documentElement
  if (theme === 'light' || theme === 'dark') dataset.theme = theme
  else delete dataset.theme
}

const darkDevice = () => window.matchMedia('(prefers-color-scheme: dark)')

export function useDeviceIsDark() {
  return useSyncExternalStore(
    (onChange) => {
      const query = darkDevice()
      query.addEventListener('change', onChange)
      return () => query.removeEventListener('change', onChange)
    },
    () => darkDevice().matches,
  )
}

const looksDark = (theme?: string) =>
  theme === 'dark' || (theme !== 'light' && darkDevice().matches)

// Fades to the theme someone picks, where the browser can.
export function changeTheme(theme: string) {
  const same = looksDark(theme) === looksDark(document.documentElement.dataset.theme)
  if (same || !document.startViewTransition) showTheme(theme)
  else document.startViewTransition(() => showTheme(theme))
}

export function useSessionTheme() {
  const { data } = useSession()
  const theme = data?.theme
  useLayoutEffect(() => {
    if (theme !== undefined) showTheme(theme)
  }, [theme])
}
