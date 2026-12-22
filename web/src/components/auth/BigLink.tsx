import { TouchTarget } from '@/components/ui/Button'
import { TextLink } from '@/components/ui/Text'

// A link that's easy to tap on a phone.
export function BigLink({
  children,
  className = '',
  ...props
}: React.ComponentProps<typeof TextLink>) {
  return (
    <TextLink {...props} className={`relative ${className}`}>
      <TouchTarget>{children as React.ReactNode}</TouchTarget>
    </TextLink>
  )
}
