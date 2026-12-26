import { TouchTarget } from '@wisconsin-auv/ui/Button'
import { TextLink } from '@wisconsin-auv/ui/Text'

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
