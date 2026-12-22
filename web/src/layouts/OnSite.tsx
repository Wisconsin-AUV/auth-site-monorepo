import { Outlet, useLocation } from 'react-router'
import { Button } from '@/components/ui/Button'
import { AuthLayout as Frame } from '@/components/ui/AuthLayout'
import { Heading } from '@/components/ui/Heading'
import PageContentBlock from '@/components/ui/PageContentBlock'
import { Text } from '@/components/ui/Text'
import { FullPageSpinner, Leave } from '@/layouts/Leave'
import { refreshSession, useSession } from '@/lib/auth'
import { errorMessage } from '@/lib/errors'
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
              <Text>{errorMessage(error)}. Check your connection, then try again.</Text>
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
