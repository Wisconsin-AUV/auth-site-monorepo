import { useQuery } from '@connectrpc/connect-query'
import { clsx } from 'clsx'
import { AppIcon } from '@/components/AppIcon'
import { Button } from '@/components/ui/Button'
import { QueryError } from '@/components/ui/Callout'
import { Heading, Subheading } from '@/components/ui/Heading'
import LoadingSpinner from '@/components/ui/LoadingSpinner'
import PageContentBlock from '@/components/ui/PageContentBlock'
import { Text } from '@/components/ui/Text'
import { AppService, type MyApp } from '@/gen/wisconsinauv/auth/v1/app_pb'
import { useUser } from '@/lib/auth'

const card =
  'flex h-full items-center gap-4 rounded-xl p-4 ring-1 ring-zinc-950/10 dark:ring-white/10'

function AppCard({ app, roles }: MyApp) {
  if (!app) return null
  const content = (
    <>
      <AppIcon app={app} className="size-12 text-xl" />
      <span className="min-w-0">
        <span className="block truncate text-base/6 font-medium text-zinc-950 sm:text-sm/6 dark:text-white">
          {app.name}
        </span>
        {roles.length > 0 && (
          <span className="block truncate text-base/6 text-zinc-500 sm:text-sm/6 dark:text-zinc-400">
            {roles.map((r) => r.label).join(', ')}
          </span>
        )}
      </span>
    </>
  )
  if (!app.url) return <div className={card}>{content}</div>
  return (
    <a
      href={app.url}
      className={clsx(
        card,
        'hover:bg-zinc-950/[2.5%] focus:outline-2 focus:outline-offset-2 focus:outline-blue-500 dark:hover:bg-white/5',
      )}
    >
      {content}
    </a>
  )
}

function NoApps() {
  const admin = useUser()?.admin
  return (
    <div className="py-16 text-center">
      <Subheading>No apps yet</Subheading>
      <Text className="mt-1">
        {admin
          ? 'Add an app, then choose who can use it.'
          : 'Ask an admin for access and the app will show up here.'}
      </Text>
      {admin && (
        <Button outline to="/admin/apps" className="mt-6">
          Manage apps
        </Button>
      )}
    </div>
  )
}

export function MyAppsPage() {
  const { data, isPending, error } = useQuery(AppService.method.listMyApps, {})

  return (
    <PageContentBlock title="Your apps · Wisconsin AUV Auth">
      <Heading>Your apps</Heading>
      {isPending ? (
        <div className="flex justify-center py-16">
          <LoadingSpinner />
        </div>
      ) : error ? (
        <QueryError title="Could not load your apps" error={error} className="mt-8" />
      ) : data.apps.length === 0 ? (
        <NoApps />
      ) : (
        <ul className="mt-8 grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {data.apps.map((a) => (
            <li key={a.app?.id}>
              <AppCard {...a} />
            </li>
          ))}
        </ul>
      )}
    </PageContentBlock>
  )
}
