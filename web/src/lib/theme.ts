import { useLayoutEffect } from 'react'
import { useSession } from './auth'

export type Theme = 'auto' | 'light' | 'dark'

// The API sets the same attribute on the page it sends, so this is for changes after that. See
// index.css.
export function showTheme(theme: string) {
  const { dataset } = document.documentElement
  if (theme === 'light' || theme === 'dark') dataset.theme = theme
  else delete dataset.theme
}

export function useSessionTheme() {
  const { data } = useSession()
  const theme = data?.theme
  useLayoutEffect(() => {
    if (theme !== undefined) showTheme(theme)
  }, [theme])
}
