import { useQuery } from '@connectrpc/connect-query'
import { PlusIcon } from '@heroicons/react/20/solid'
import { useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { Badge } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { QueryError } from '@/components/ui/Callout'
import { Heading, Subheading } from '@/components/ui/Heading'
import LoadingSpinner from '@/components/ui/LoadingSpinner'
import PageContentBlock from '@/components/ui/PageContentBlock'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/Table'
import { Text } from '@/components/ui/Text'
import { GroupService } from '@/gen/wisconsinauv/auth/v1/group_pb'
import { formatNumber } from '@/lib/format'
import { GroupDialog } from './GroupDialog'

export function GroupsPage() {
  const { data, isPending, error } = useQuery(GroupService.method.listGroups, {})
  const [creating, setCreating] = useState(false)
  const navigate = useNavigate()

  return (
    <PageContentBlock title="Groups · Admin · Wisconsin AUV Auth">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <Heading>Groups</Heading>
        <Button color="sky" onClick={() => setCreating(true)}>
          <PlusIcon data-slot="icon" />
          New group
        </Button>
      </div>

      {isPending ? (
        <div className="flex justify-center py-16">
          <LoadingSpinner />
        </div>
      ) : error ? (
        <QueryError title="Could not load groups" error={error} className="mt-8" />
      ) : data.groups.length === 0 ? (
        <div className="py-16 text-center">
          <Subheading>No groups yet</Subheading>
          <Text className="mt-1">A group gives everyone in it the same access to apps.</Text>
        </div>
      ) : (
        <Table className="mt-8 [--gutter:--spacing(6)] lg:[--gutter:--spacing(10)]">
          <TableHead>
            <TableRow>
              <TableHeader>Group</TableHeader>
              <TableHeader className="text-right">Members</TableHeader>
              <TableHeader>Gives</TableHeader>
            </TableRow>
          </TableHead>
          <TableBody>
            {data.groups.map(({ group, description, memberCount, apps }) => (
              <TableRow key={group?.id}>
                <TableCell>
                  <Link to={`/admin/groups/${group?.id}`} className="group">
                    <div className="font-medium text-zinc-950 group-hover:underline dark:text-white">
                      {group?.name}
                    </div>
                    {description && (
                      <div className="max-w-xs truncate text-zinc-500 dark:text-zinc-400">
                        {description}
                      </div>
                    )}
                  </Link>
                </TableCell>
                <TableCell className="text-right tabular-nums">
                  {formatNumber(memberCount)}
                </TableCell>
                <TableCell>
                  <div className="flex max-w-sm flex-wrap gap-1.5">
                    {apps.length === 0 && (
                      <span className="text-zinc-500 dark:text-zinc-400">Nothing yet</span>
                    )}
                    {apps.map(({ app, role }) => (
                      <Badge key={app?.id} color={role?.removed ? 'amber' : 'zinc'}>
                        {role ? `${app?.name}: ${role.label}` : app?.name}
                        {role?.removed && ' (removed)'}
                      </Badge>
                    ))}
                  </div>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}

      <GroupDialog
        open={creating}
        onClose={() => setCreating(false)}
        onCreated={(id) => void navigate(`/admin/groups/${id}`)}
      />
    </PageContentBlock>
  )
}
