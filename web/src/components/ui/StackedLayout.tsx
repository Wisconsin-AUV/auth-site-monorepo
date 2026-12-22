import type React from 'react'

export function StackedLayout({
  navbar,
  children,
}: React.PropsWithChildren<{ navbar: React.ReactNode }>) {
  return (
    <div className="relative isolate flex min-h-svh w-full flex-col bg-white lg:bg-zinc-100 dark:bg-zinc-900 dark:lg:bg-zinc-950">
      <header className="px-4">{navbar}</header>
      <main className="flex flex-1 flex-col pb-2 lg:px-2">
        <div className="grow lg:rounded-lg lg:bg-white lg:shadow-xs lg:ring-1 lg:ring-zinc-950/5 dark:lg:bg-zinc-900 dark:lg:ring-white/10">
          {children}
        </div>
      </main>
    </div>
  )
}
