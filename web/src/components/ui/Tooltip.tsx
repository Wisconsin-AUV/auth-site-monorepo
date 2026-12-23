import { clsx } from 'clsx'
import { cloneElement, useId, useLayoutEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'

const EDGE = 8

// Tooltip says more about a link or button when it's pointed at, or focused with the keyboard. It's
// drawn at the end of the page, since a table would cut it off.
export function Tooltip({
  content,
  className,
  children,
}: {
  content: React.ReactNode
  className?: string
  children: React.ReactElement<{ 'aria-describedby'?: string }>
}) {
  const id = useId()
  const [open, setOpen] = useState(false)
  const anchorRef = useRef<HTMLSpanElement>(null)
  const tipRef = useRef<HTMLDivElement>(null)

  useLayoutEffect(() => {
    const anchor = anchorRef.current?.getBoundingClientRect()
    const tip = tipRef.current
    if (!open || !anchor || !tip) return
    const centered = anchor.left + (anchor.width - tip.offsetWidth) / 2
    const rightmost = document.documentElement.clientWidth - tip.offsetWidth - EDGE
    const above = anchor.top - tip.offsetHeight
    tip.style.left = `${Math.max(EDGE, Math.min(centered, rightmost))}px`
    tip.style.top = `${above >= 0 ? above : anchor.bottom}px`

    const close = () => setOpen(false)
    const onKeyDown = (e: KeyboardEvent) => e.key === 'Escape' && close()
    // Captured, because the table scrolls on its own and scroll events don't bubble.
    window.addEventListener('scroll', close, true)
    window.addEventListener('keydown', onKeyDown)
    return () => {
      window.removeEventListener('scroll', close, true)
      window.removeEventListener('keydown', onKeyDown)
    }
  }, [open])

  return (
    // React counts the portal as inside this span, so moving onto the tooltip doesn't close it.
    <span
      ref={anchorRef}
      className={clsx('inline-flex', className)}
      onMouseEnter={() => setOpen(true)}
      onMouseLeave={() => setOpen(false)}
      onFocus={(e) => {
        // A closing dialog or menu can return focus here without anyone asking for a tooltip.
        if (e.target.matches(':focus-visible')) setOpen(true)
      }}
      onBlur={() => setOpen(false)}
    >
      {cloneElement(children, { 'aria-describedby': open ? id : undefined })}
      {open &&
        createPortal(
          // The padding bridges the gap, so the pointer can cross it.
          <div ref={tipRef} className="animate-appear fixed top-0 left-0 z-50 py-1.5">
            <div
              id={id}
              role="tooltip"
              className="max-w-xs rounded-lg bg-white px-3 py-2 text-sm/5 text-zinc-950 shadow-lg ring-1 ring-zinc-950/10 sm:text-xs/5 dark:bg-zinc-800 dark:text-white dark:ring-white/10 dark:ring-inset"
            >
              {content}
            </div>
          </div>,
          document.body,
        )}
    </span>
  )
}
