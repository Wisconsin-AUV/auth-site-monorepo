import { timestampDate } from '@bufbuild/protobuf/wkt'
import { useInfiniteQuery, useQuery } from '@connectrpc/connect-query'
import { keepPreviousData } from '@tanstack/react-query'
import { Avatar } from '@wisconsin-auv/ui/Avatar'
import { Button } from '@wisconsin-auv/ui/Button'
import { QueryError } from '@wisconsin-auv/ui/Callout'
import { Combobox, ComboboxLabel, ComboboxOption } from '@wisconsin-auv/ui/Combobox'
import { Heading } from '@wisconsin-auv/ui/Heading'
import { PageSpinner } from '@wisconsin-auv/ui/LoadingSpinner'
import PageContentBlock from '@wisconsin-auv/ui/PageContentBlock'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@wisconsin-auv/ui/Table'
import { useState } from 'react'
import { UserLink } from '@/components/UserLink'
import { AuditService } from '@/gen/wisconsinauv/auth/v1/audit_pb'
import { summarize } from '@/lib/audit'
import { auditPages } from '@/lib/pageData'
import { formatRelative } from '@/lib/format'

const fullDate = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'medium' })

const everyone = { id: '', name: 'Everyone' }

// Puts each group's prefix, like "user.", before the actions in it.
function withGroups(actions: string[]) {
  const prefixes = new Set(actions.map((a) => `${a.split('.')[0]}.`))
  return [...prefixes].flatMap((p) => [p, ...actions.filter((a) => a.startsWith(p))])
}

export function AuditPage() {
  const [actorId, setActorId] = useState('')
  const [actionPrefix, setActionPrefix] = useState('')
  const filters = useQuery(AuditService.method.listAuditFilters, {})
  const { data, isPending, error, fetchNextPage, hasNextPage, isFetchingNextPage } =
    useInfiniteQuery(
      AuditService.method.listAuditLog,
      { actorId, actionPrefix, pageToken: '' },
      { ...auditPages, placeholderData: keepPreviousData },
    )
  const actors = filters.data?.actors ?? []
  const entries = data?.pages.flatMap((p) => p.entries) ?? []
  const filtered = actorId !== '' || actionPrefix !== ''

  return (
    <PageContentBlock title="Audit log · Admin · Wisconsin AUV Auth">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <Heading>Audit log</Heading>
        <div className="flex w-full gap-3 sm:w-auto">
          <Combobox
            aria-label="Actor"
            placeholder="Everyone"
            options={[everyone, ...actors]}
            value={actors.find((a) => a.id === actorId) ?? null}
            onChange={(a) => setActorId(a?.id ?? '')}
            displayValue={(a) => a?.name}
            className="sm:w-60"
          >
            {(a) => (
              <ComboboxOption value={a}>
                {a.id && <Avatar seed={a.id} />}
                <ComboboxLabel>{a.name}</ComboboxLabel>
              </ComboboxOption>
            )}
          </Combobox>
          <Combobox
            aria-label="Action"
            placeholder="All actions"
            options={['', ...withGroups(filters.data?.actions ?? [])]}
            value={actionPrefix || null}
            onChange={(a) => setActionPrefix(a ?? '')}
            displayValue={(a) => a?.replace(/\.$/, '.*')}
            className="sm:w-48"
          >
            {(a) => (
              <ComboboxOption value={a}>
                <ComboboxLabel>{a.replace(/\.$/, '.*') || 'All actions'}</ComboboxLabel>
              </ComboboxOption>
            )}
          </Combobox>
        </div>
      </div>

      {isPending ? (
        <PageSpinner />
      ) : error ? (
        <QueryError title="Could not load the audit log" error={error} className="mt-8" />
      ) : entries.length === 0 ? (
        <p className="py-10 text-center text-sm/6 text-zinc-500 dark:text-zinc-400">
          {filtered ? 'No matching entries' : 'No entries yet'}
        </p>
      ) : (
        <Table className="mt-8 [--gutter:--spacing(6)] lg:[--gutter:--spacing(10)]">
          <TableHead>
            <TableRow>
              <TableHeader>Time</TableHeader>
              <TableHeader>Actor</TableHeader>
              <TableHeader>Action</TableHeader>
              <TableHeader>Target</TableHeader>
              <TableHeader>Details</TableHeader>
            </TableRow>
          </TableHead>
          <TableBody>
            {entries.map((e) => {
              const at = e.at ? timestampDate(e.at) : null
              return (
                <TableRow key={String(e.id)}>
                  <TableCell
                    className="whitespace-nowrap text-zinc-500 dark:text-zinc-400"
                    title={at ? `${fullDate.format(at)}${e.ip ? ` · ${e.ip}` : ''}` : undefined}
                  >
                    {at ? formatRelative(at) : ''}
                  </TableCell>
                  <TableCell>
                    <UserLink user={e.actor} fallback={e.actorName || 'System'} />
                  </TableCell>
                  <TableCell className="font-mono text-xs">{e.action}</TableCell>
                  <TableCell>
                    {e.targetUser ? (
                      <UserLink user={e.targetUser} />
                    ) : (
                      <>
                        {e.targetName || e.targetId}
                        {e.targetType && (
                          <span className="ml-2 text-zinc-500 dark:text-zinc-400">
                            {e.targetType.replace('_', ' ')}
                          </span>
                        )}
                      </>
                    )}
                  </TableCell>
                  <TableCell className="max-w-sm truncate text-zinc-500 dark:text-zinc-400">
                    {summarize(e.details)}
                  </TableCell>
                </TableRow>
              )
            })}
          </TableBody>
        </Table>
      )}
      {hasNextPage && (
        <div className="mt-6 flex justify-center">
          <Button outline disabled={isFetchingNextPage} onClick={() => void fetchNextPage()}>
            Load more
          </Button>
        </div>
      )}
    </PageContentBlock>
  )
}
