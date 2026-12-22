import { type Timestamp, timestampDate } from '@bufbuild/protobuf/wkt'
import { useMutation, useQuery } from '@connectrpc/connect-query'
import { useState } from 'react'
import { ConfirmAlert } from '@/components/ConfirmAlert'
import { Badge } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { QueryError } from '@/components/ui/Callout'
import { Heading } from '@/components/ui/Heading'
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
import { SigningKeyService, SigningKeyState } from '@/gen/wisconsinauv/auth/v1/signing_key_pb'
import { flash } from '@/lib/flash'
import { formatDate } from '@/lib/format'
import { invalidateService } from '@/lib/queryClient'

function StateBadge({ state }: { state: SigningKeyState }) {
  switch (state) {
    case SigningKeyState.NEXT:
      return <Badge color="sky">Next</Badge>
    case SigningKeyState.CURRENT:
      return <Badge color="green">In use</Badge>
    default:
      return <Badge>Old</Badge>
  }
}

const date = (at: Timestamp | undefined) => (at ? formatDate(timestampDate(at)) : '—')

export function SigningKeysPage() {
  const { data, isPending, error } = useQuery(SigningKeyService.method.listSigningKeys, {})
  const [open, setOpen] = useState(false)
  const replace = useMutation(SigningKeyService.method.replaceSigningKeys, {
    onSuccess: async () => {
      await invalidateService(SigningKeyService)
      setOpen(false)
      flash.success('Signing keys replaced')
    },
  })

  return (
    <PageContentBlock title="Signing keys · Admin · Wisconsin AUV Auth">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <Heading>Signing keys</Heading>
          <Text className="mt-1">
            Apps use these to check that a sign-in came from us.
            {data && ` The next one takes over on ${date(data.nextAt)}.`}
          </Text>
        </div>
        <Button outline onClick={() => setOpen(true)}>
          Replace now
        </Button>
      </div>

      {isPending ? (
        <div className="flex justify-center py-16">
          <LoadingSpinner />
        </div>
      ) : error ? (
        <QueryError title="Could not load the signing keys" error={error} className="mt-8" />
      ) : (
        <Table className="mt-8 [--gutter:--spacing(6)] lg:[--gutter:--spacing(10)]">
          <TableHead>
            <TableRow>
              <TableHeader>Key ID</TableHeader>
              <TableHeader>Status</TableHeader>
              <TableHeader>Signs from</TableHeader>
              <TableHeader>Removed on</TableHeader>
            </TableRow>
          </TableHead>
          <TableBody>
            {data.keys.map((k) => (
              <TableRow key={k.id}>
                <TableCell className="font-mono text-xs">{k.id}</TableCell>
                <TableCell>
                  <StateBadge state={k.state} />
                </TableCell>
                <TableCell>{date(k.activeAt)}</TableCell>
                <TableCell>{date(k.expiresAt)}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}

      <ConfirmAlert
        open={open}
        onClose={() => {
          setOpen(false)
          replace.reset()
        }}
        onConfirm={() => replace.mutate({})}
        busy={replace.isPending}
        error={replace.error}
        title="Replace the signing keys now?"
        description="Do this if a key may have leaked. A new key signs right away, and the ones here stop working. Nobody is signed out, but someone in the middle of signing in to an app may have to start over."
        confirmLabel="Replace keys"
      />
    </PageContentBlock>
  )
}
