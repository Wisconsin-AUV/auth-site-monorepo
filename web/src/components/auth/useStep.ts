import { useCallback, useEffect } from 'react'
import { useLocation, useNavigate } from 'react-router'

// The step of a form, kept in the browser's history so its Back button goes to
// the step before instead of leaving the page. What was typed isn't kept there,
// so a page that loads partway through starts over.
export function useStep<S extends string>(first: S) {
  const { state } = useLocation()
  const navigate = useNavigate()

  const goTo = useCallback(
    (step: S, { replace = false } = {}) => {
      void navigate({ search: window.location.search }, { state: { step }, replace })
    },
    [navigate],
  )
  const back = useCallback(() => void navigate(-1), [navigate])

  const step = ((state as { step?: S } | null)?.step ?? first) as S
  useEffect(() => {
    if (step !== first) goTo(first, { replace: true })
    // Only for the step it loaded on.
    // oxlint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  return { step, goTo, back }
}
