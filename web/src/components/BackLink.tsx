import { ChevronLeftIcon } from '@heroicons/react/16/solid'
import { TextLink } from '@/components/ui/Text'

export function BackLink({ to, children }: { to: string; children: React.ReactNode }) {
  return (
    <TextLink
      to={to}
      className="inline-flex items-center gap-1 text-sm/6 text-zinc-500 no-underline dark:text-zinc-400"
    >
      <ChevronLeftIcon className="size-4 fill-zinc-400" />
      {children}
    </TextLink>
  )
}
