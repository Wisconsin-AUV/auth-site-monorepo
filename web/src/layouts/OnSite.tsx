import { Outlet, useLocation } from 'react-router'
import { Button } from '@/components/ui/Button'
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
      <div className="flex h-svh flex-col items-center justify-center gap-4 p-6 text-center">
        <Text>Could not load Wisconsin AUV Auth: {errorMessage(error)}</Text>
        <Button outline onClick={() => refreshSession()}>
          Try again
        </Button>
      </div>
    )
  }
  if (!onSite(data, site)) return <Leave to={siteUrl(data, site) + pathname + search} />
  return <Outlet />
}
