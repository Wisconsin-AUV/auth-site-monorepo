import { AuthLayout as Frame } from '@wisconsin-auv/ui/AuthLayout'
import { Button } from '@wisconsin-auv/ui/Button'
import { Heading } from '@wisconsin-auv/ui/Heading'
import PageContentBlock from '@wisconsin-auv/ui/PageContentBlock'
import { Text } from '@wisconsin-auv/ui/Text'
import { errorMessage } from '@wisconsin-auv/ui/errors'
import { Outlet, useLocation } from 'react-router'
import { FullPageSpinner, Leave } from '@/layouts/Leave'
import { refreshSession, useSession } from '@/lib/auth'
import { onSite, siteUrl, type Site } from '@/lib/site'

// Moves pages opened on the wrong origin to the one that has them.
export function OnSite({ site }: { site: Site }) {
  const { data, isPending, error } = useSession()
  const { pathname, search } = useLocation()

  if (isPending) return <FullPageSpinner />
  if (!data) {
    return (
      <Frame>
        <PageContentBlock title="Could not load · Wisconsin AUV Auth" width="w-full max-w-sm">
          <div className="grid grid-cols-1 gap-6">
            <div className="mb-2 space-y-2 text-center">
              <Heading>We couldn’t load this page</Heading>
              <Text>{errorMessage(error)}</Text>
            </div>
            <Button onClick={() => refreshSession()}>Try again</Button>
          </div>
        </PageContentBlock>
      </Frame>
    )
  }
  if (!onSite(data, site)) return <Leave to={siteUrl(data, site) + pathname + search} />
  return <Outlet />
}
