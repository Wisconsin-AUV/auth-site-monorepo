import type React from 'react'

export function AuthLayout({
  children,
  aside,
  footer,
}: {
  children: React.ReactNode
  aside?: React.ReactNode
  footer?: React.ReactNode
}) {
  return (
    <main className="flex min-h-dvh flex-col p-2">
      <div className="relative flex grow flex-col p-6 lg:rounded-lg lg:bg-white lg:p-10 lg:pb-4 lg:shadow-xs lg:ring-1 lg:ring-zinc-950/5 dark:lg:bg-zinc-900 dark:lg:ring-white/10">
        <img
          src="/favicon.svg"
          alt=""
          className="mb-6 size-8 self-center lg:absolute lg:top-6 lg:left-6 lg:mb-0"
        />
        <div className="flex grow items-center justify-center">{children}</div>
        {/* Beside the page where there's room, so the page itself stays put. */}
        {aside && (
          <aside className="mx-auto w-full max-w-sm pt-10 xl:absolute xl:inset-y-10 xl:right-10 xl:flex xl:w-80 xl:flex-col xl:justify-center xl:pt-0">
            {aside}
          </aside>
        )}
        {footer && <footer className="pt-10 text-center">{footer}</footer>}
      </div>
    </main>
  )
}
