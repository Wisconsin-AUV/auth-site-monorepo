import type React from 'react'

export function AuthLayout({
  children,
  footer,
}: {
  children: React.ReactNode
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
        {footer && <footer className="pt-10 text-center">{footer}</footer>}
      </div>
    </main>
  )
}
