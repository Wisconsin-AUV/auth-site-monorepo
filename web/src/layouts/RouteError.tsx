import { AuthLayout as Frame } from '@wisconsin-auv/ui/AuthLayout'
import { Button } from '@wisconsin-auv/ui/Button'
import { Heading } from '@wisconsin-auv/ui/Heading'
import PageContentBlock from '@wisconsin-auv/ui/PageContentBlock'
import { Text } from '@wisconsin-auv/ui/Text'

// Mostly for tabs left open during a deploy, which ask for code the server no longer has.
export function RouteError() {
  return (
    <Frame>
      <PageContentBlock title="Could not load · Wisconsin AUV Auth" width="w-full max-w-sm">
        <div className="grid grid-cols-1 gap-6">
          <div className="mb-2 space-y-2 text-center">
            <Heading>We couldn’t load this page</Heading>
            <Text>This site may have been updated since you opened it. Reload to try again.</Text>
          </div>
          <Button onClick={() => window.location.reload()}>Reload</Button>
        </div>
      </PageContentBlock>
    </Frame>
  )
}
