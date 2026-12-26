import { Button } from '@wisconsin-auv/ui/Button'
import { Heading } from '@wisconsin-auv/ui/Heading'
import PageContentBlock from '@wisconsin-auv/ui/PageContentBlock'
import { Text } from '@wisconsin-auv/ui/Text'

export function NotFound() {
  return (
    <PageContentBlock title="Not found · Wisconsin AUV Auth">
      <div className="py-24 text-center">
        <p className="text-sm font-semibold text-zinc-500 dark:text-zinc-400">404</p>
        <Heading className="mt-2">Page not found</Heading>
        <Text className="mt-2">That page does not exist or was deleted.</Text>
        <Button to="/" className="mt-8">
          Back home
        </Button>
      </div>
    </PageContentBlock>
  )
}
