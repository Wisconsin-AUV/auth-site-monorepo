import { useReducedMotion } from 'motion/react'
import { useLayoutEffect, useRef } from 'react'
import { Outlet, useLocation } from 'react-router'
import { FADE_S, OPEN_S } from '@/components/auth/motion'

// Moves from one step to the next: the space it takes changes to the new
// step's height, then the new step fades in. Nothing of the old step stays
// around, so focus and what's typed always go to the new one.
export function Swap({
  step,
  fadeFirst = false,
  children,
}: {
  step: string
  fadeFirst?: boolean
  children: React.ReactNode
}) {
  const ref = useRef<HTMLDivElement>(null)
  const reduceMotion = useReducedMotion()
  const shown = useRef(fadeFirst ? null : step)

  // The height last on screen, which is partway when a swap is interrupted.
  const height = useRef<number>(undefined)
  useLayoutEffect(() => {
    if (!ref.current || typeof ResizeObserver === 'undefined') return
    const el = ref.current
    const observer = new ResizeObserver(() => {
      height.current = el.offsetHeight
    })
    observer.observe(el)
    return () => observer.disconnect()
  }, [])

  useLayoutEffect(() => {
    const el = ref.current
    if (step === shown.current || !el?.animate) return
    shown.current = step
    for (const running of el.getAnimations()) running.cancel()

    const from = height.current
    const moves = from !== undefined && !reduceMotion
    if (moves) {
      el.animate(
        [
          { height: `${from}px`, overflow: 'clip' },
          { height: `${el.offsetHeight}px`, overflow: 'clip' },
        ],
        { duration: OPEN_S * 1000, easing: 'ease-out' },
      )
    }
    el.animate([{ opacity: 0 }, { opacity: 1 }], {
      delay: moves ? OPEN_S * 1000 : 0,
      duration: FADE_S * 1000,
      fill: 'backwards',
    })
  }, [step, reduceMotion])

  return (
    <div ref={ref} className="w-full">
      {children}
    </div>
  )
}

// A layout's page, swapped when the address moves to another one.
export function SwapOutlet() {
  const { pathname } = useLocation()
  return (
    <Swap step={pathname} fadeFirst>
      <Outlet />
    </Swap>
  )
}
