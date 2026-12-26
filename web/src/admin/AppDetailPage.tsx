import { useQuery } from '@connectrpc/connect-query'
import { BackLink } from '@wisconsin-auv/ui/BackLink'
import { Badge } from '@wisconsin-auv/ui/Badge'
import { QueryError } from '@wisconsin-auv/ui/Callout'
import { Heading } from '@wisconsin-auv/ui/Heading'
import { PageSpinner } from '@wisconsin-auv/ui/LoadingSpinner'
import PageContentBlock from '@wisconsin-auv/ui/PageContentBlock'
import { SegmentedTabs } from '@wisconsin-auv/ui/SegmentedTabs'
import { useParams, useSearchParams } from 'react-router'
import { AppIcon } from '@/components/AppIcon'
import { AppService } from '@/gen/wisconsinauv/auth/v1/app_pb'
import { AppAccessTab } from './AppAccessTab'
import { AppPreferencesTab } from './AppPreferencesTab'
import { AppRolesTab } from './AppRolesTab'
import { AppSettingsTab } from './AppSettingsTab'

const tabs = [
  { key: 'access', label: 'Who can use it' },
  { key: 'roles', label: 'Roles' },
  { key: 'preferences', label: 'Preferences' },
  { key: 'settings', label: 'Settings' },
]

export function AppDetailPage() {
  const { id = '' } = useParams()
  const [params, setParams] = useSearchParams()
  const { data, isPending, error } = useQuery(AppService.method.getApp, { id })
  const app = data?.app
  // This site isn't connected like other apps, so it has nothing to show in the last two.
  const shown = app?.internal ? tabs.slice(0, 2) : tabs
  const tab = shown.find((t) => t.key === params.get('tab'))?.key ?? 'access'

  return (
    <PageContentBlock title={`${app?.name ?? 'App'} · Admin · Wisconsin AUV Auth`}>
      <BackLink to="/admin/apps">Apps</BackLink>

      {isPending ? (
        <PageSpinner />
      ) : !app ? (
        <QueryError title="Could not load the app" error={error} className="mt-8" />
      ) : (
        <>
          <div className="mt-4 flex flex-wrap items-center justify-between gap-4">
            <div className="flex min-w-0 items-center gap-4">
              <AppIcon app={app} className="size-12 text-xl" />
              <div className="min-w-0">
                <div className="flex flex-wrap items-center gap-2">
                  <Heading>{app.name}</Heading>
                  {app.internal && <Badge color="sky">This site</Badge>}
                </div>
                {app.url && (
                  <a
                    href={app.url}
                    className="block truncate text-sm/6 text-zinc-500 hover:underline dark:text-zinc-400"
                  >
                    {app.url}
                  </a>
                )}
              </div>
            </div>
            <SegmentedTabs
              options={shown}
              value={tab}
              onChange={(key) => setParams(key === 'access' ? {} : { tab: key }, { replace: true })}
            />
          </div>

          {tab === 'access' && <AppAccessTab app={app} settings={data} />}
          {tab === 'roles' && <AppRolesTab app={app} settings={data} />}
          {tab === 'preferences' && <AppPreferencesTab settings={data} />}
          {tab === 'settings' && <AppSettingsTab app={app} settings={data} />}
        </>
      )}
    </PageContentBlock>
  )
}
