import * as Headless from '@headlessui/react'
import { useMutation, useQuery } from '@connectrpc/connect-query'
import { useMutation as useAsyncMutation } from '@tanstack/react-query'
import { MagnifyingGlassIcon, PlusIcon } from '@heroicons/react/20/solid'
import { Avatar } from '@wisconsin-auv/ui/Avatar'
import { Badge, type BadgeColor } from '@wisconsin-auv/ui/Badge'
import { Button } from '@wisconsin-auv/ui/Button'
import { FormError, QueryError } from '@wisconsin-auv/ui/Callout'
import { CheckList } from '@wisconsin-auv/ui/CheckList'
import { CopyButton } from '@wisconsin-auv/ui/CopyButton'
import { Dialog, DialogActions, DialogBody, DialogTitle } from '@wisconsin-auv/ui/Dialog'
import {
  Dropdown,
  DropdownButton,
  DropdownItem,
  DropdownLabel,
  DropdownMenu,
} from '@wisconsin-auv/ui/Dropdown'
import { Description, Field, FieldGroup, Label } from '@wisconsin-auv/ui/Fieldset'
import { Heading, Subheading } from '@wisconsin-auv/ui/Heading'
import { Input, InputGroup } from '@wisconsin-auv/ui/Input'
import { Listbox, ListboxLabel, ListboxOption } from '@wisconsin-auv/ui/Listbox'
import { PageSpinner } from '@wisconsin-auv/ui/LoadingSpinner'
import PageContentBlock from '@wisconsin-auv/ui/PageContentBlock'
import { SegmentedTabs } from '@wisconsin-auv/ui/SegmentedTabs'
import { Switch } from '@wisconsin-auv/ui/Switch'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@wisconsin-auv/ui/Table'
import { Text } from '@wisconsin-auv/ui/Text'
import { flash } from '@wisconsin-auv/ui/flash'
import { useState, type ReactNode } from 'react'
import { useSearchParams } from 'react-router'
import { EmailsField } from '@/components/EmailsField'
import { When } from '@/components/When'
import { useEmailList } from '@/components/useEmailList'
import { UserLink } from '@/components/UserLink'
import type { Attribute } from '@/gen/wisconsinauv/auth/v1/attribute_pb'
import { GroupService } from '@/gen/wisconsinauv/auth/v1/group_pb'
import {
  InviteService,
  InviteState,
  type ApprovedEmail,
  type CreateInviteResponse,
  type Invite,
} from '@/gen/wisconsinauv/auth/v1/invite_pb'
import type { Profile } from '@/gen/wisconsinauv/auth/v1/user_pb'
import { useSession } from '@/lib/auth'
import { plural } from '@/lib/format'
import { invalidateService } from '@/lib/queryClient'
import {
  AttributeFields,
  fromValues,
  GivenAttributes,
  useAttributes,
  type Values,
} from './attributes'

const tableClass = 'mt-6 [--gutter:--spacing(6)] lg:[--gutter:--spacing(10)]'

const expiries = [
  { hours: 24, label: '1 day' },
  { hours: 24 * 7, label: '7 days' },
  { hours: 24 * 30, label: '30 days' },
  { hours: 24 * 90, label: '90 days' },
]

const states: Record<InviteState, [string, BadgeColor]> = {
  [InviteState.UNSPECIFIED]: ['', 'zinc'],
  [InviteState.ACTIVE]: ['Active', 'emerald'],
  [InviteState.EXPIRED]: ['Expired', 'zinc'],
  [InviteState.REVOKED]: ['Revoked', 'red'],
  [InviteState.USED_UP]: ['Used up', 'zinc'],
}

function Loading() {
  return <PageSpinner />
}

function Empty({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="py-16 text-center">
      <Subheading>{title}</Subheading>
      <Text className="mt-1">{children}</Text>
    </div>
  )
}

// Resend's free plan sends 100 emails a day. This leaves some for sign-in codes.
const maxInvites = 50

function CreatedInvites({
  created,
  onClose,
}: {
  created: CreateInviteResponse[]
  onClose: () => void
}) {
  const [first] = created
  const [search, setSearch] = useState('')
  const query = search.trim().toLowerCase()
  const shown = created.filter(({ invite }) => invite?.email.includes(query))
  return (
    <>
      <DialogTitle>
        {created.length > 1
          ? `${created.length} invites sent`
          : first?.invite?.email
            ? 'Invite sent'
            : 'Invite link'}
      </DialogTitle>
      <DialogBody>
        {created.length > 1 ? (
          <>
            <Text>Copy the links now if you need them. They’re only shown once.</Text>
            <div className="mt-4 flex items-center justify-end gap-3 *:data-[slot=control]:flex-1">
              {created.length > 10 && (
                <InputGroup>
                  <MagnifyingGlassIcon data-slot="icon" />
                  <Input
                    type="search"
                    aria-label="Search sent invites"
                    placeholder="Search"
                    value={search}
                    onChange={(e) => setSearch(e.target.value)}
                  />
                </InputGroup>
              )}
              <div className="shrink-0">
                <CopyButton
                  // Tabs and new lines paste into a spreadsheet as two columns.
                  text={created.map(({ invite, url }) => `${invite?.email}\t${url}`).join('\n')}
                  label="all"
                  variant="labeled"
                />
              </div>
            </div>
            <ul className="mt-3 divide-y divide-zinc-950/5 dark:divide-white/5">
              {shown.map(({ invite, url }) => (
                <li key={url} className="flex items-center justify-between gap-4">
                  <span className="min-w-0 truncate text-sm/6 text-zinc-950 dark:text-white">
                    {invite?.email}
                  </span>
                  <CopyButton text={url} label={`link for ${invite?.email}`} variant="icon" />
                </li>
              ))}
            </ul>
            {shown.length === 0 && (
              <Text className="py-6 text-center">No emails match “{search.trim()}”</Text>
            )}
          </>
        ) : (
          first && (
            <Field>
              <Label>Link</Label>
              <Description>Shown once.</Description>
              <div className="mt-3 flex gap-2">
                <Input readOnly value={first.url} onFocus={(e) => e.target.select()} />
                <CopyButton text={first.url} label="link" />
              </div>
            </Field>
          )
        )}
      </DialogBody>
      <DialogActions>
        <Button onClick={onClose}>Done</Button>
      </DialogActions>
    </>
  )
}

function NewInviteDialog({
  open,
  onClose,
  attributes,
}: {
  open: boolean
  onClose: () => void
  attributes: Attribute[]
}) {
  const canEmail = useSession().data?.emailCodesEnabled ?? false
  const groups = useQuery(GroupService.method.listGroups, {}, { enabled: open })
  const blank = {
    groupIds: [] as string[],
    maxUses: 1,
    hours: 24 * 7,
    note: '',
    attributes: {} as Values,
  }
  const [form, setForm] = useState(blank)
  const emails = useEmailList(maxInvites)
  const [created, setCreated] = useState<CreateInviteResponse[]>([])
  const [sending, setSending] = useState<{ total: number } | null>(null)
  const create = useMutation(InviteService.method.createInvite)

  const submit = async () => {
    const to = emails.submit()
    if (!to) return
    setSending({ total: created.length + Math.max(to.length, 1) })
    try {
      // One at a time, so a failure leaves the unsent emails in the box to retry
      // and nobody is invited twice.
      for (const email of to.length > 0 ? to : ['']) {
        const res = await create.mutateAsync({
          groupIds: form.groupIds,
          maxUses: form.maxUses,
          expiresInHours: form.hours,
          note: form.note,
          attributes: fromValues(form.attributes),
          email,
        })
        setCreated((c) => [...c, res])
        emails.remove([email])
      }
    } catch {
      // create.error is shown in the form.
    }
    setSending(null)
    await invalidateService(InviteService)
  }
  const close = () => {
    // Closing would hide which emails were sent.
    if (sending) return
    onClose()
    create.reset()
    setCreated([])
    setForm(blank)
    emails.clear()
  }

  if (created.length > 0 && !sending && emails.all.length === 0) {
    return (
      <Dialog open={open} onClose={close} size="lg">
        <CreatedInvites created={created} onClose={close} />
      </Dialog>
    )
  }

  return (
    <Dialog open={open} onClose={close} size="lg">
      <form
        onSubmit={(e) => {
          e.preventDefault()
          void submit()
        }}
      >
        <DialogTitle>New invite</DialogTitle>
        <DialogBody>
          <FieldGroup>
            <div className="grid grid-cols-1 gap-6 sm:grid-cols-2">
              <Field>
                <Label>{emails.all.length > 1 ? 'Uses per link' : 'Uses'}</Label>
                <Input
                  type="number"
                  min={1}
                  max={100}
                  required
                  value={form.maxUses}
                  onChange={(e) => setForm((f) => ({ ...f, maxUses: Number(e.target.value) }))}
                />
              </Field>
              <Field>
                <Label>Expires in</Label>
                <Listbox value={form.hours} onChange={(hours) => setForm((f) => ({ ...f, hours }))}>
                  {expiries.map((x) => (
                    <ListboxOption key={x.hours} value={x.hours}>
                      <ListboxLabel>{x.label}</ListboxLabel>
                    </ListboxOption>
                  ))}
                </Listbox>
              </Field>
            </div>
            <Field>
              <Label>Note</Label>
              <Input
                value={form.note}
                maxLength={200}
                placeholder="Fall recruits"
                onChange={(e) => setForm((f) => ({ ...f, note: e.target.value }))}
              />
            </Field>
            <AttributeFields
              attributes={attributes}
              values={form.attributes}
              onChange={(values) => setForm((f) => ({ ...f, attributes: values }))}
            />
            <EmailsField
              label="Email the link to"
              description={
                canEmail ? 'Optional. Each person gets their own link.' : 'Email is off.'
              }
              emails={emails}
              tooMany={`Up to ${maxInvites} at a time. For more, use Approved emails.`}
              disabled={!canEmail || sending !== null}
            />
            {groups.error ? (
              <QueryError title="Could not load groups" error={groups.error} />
            ) : (
              groups.data &&
              groups.data.groups.length > 0 && (
                <CheckList
                  label="Groups to add them to"
                  options={groups.data.groups.flatMap(({ group, description }) =>
                    group ? [{ id: group.id, name: group.name, detail: description }] : [],
                  )}
                  selected={form.groupIds}
                  onChange={(groupIds) => setForm((f) => ({ ...f, groupIds }))}
                />
              )
            )}
            <FormError
              title={
                created.length > 0
                  ? `${plural(created.length, 'invite was', 'invites were')} sent, but not the rest`
                  : undefined
              }
              error={create.error}
            />
          </FieldGroup>
        </DialogBody>
        <DialogActions>
          <Button plain onClick={close} disabled={sending !== null}>
            Cancel
          </Button>
          <Button type="submit" disabled={sending !== null || emails.tooMany}>
            {sending && sending.total > 1
              ? `Sending ${created.length + 1} of ${sending.total}…`
              : emails.all.length > 1
                ? `Send ${emails.all.length} invites`
                : emails.all.length === 1
                  ? 'Create and send'
                  : 'Create link'}
          </Button>
        </DialogActions>
      </form>
    </Dialog>
  )
}

const maxAvatars = 3

// An invite can have 100 uses, so the names are in a menu to keep rows short.
function UsedBy({ people }: { people: Profile[] }) {
  const more = people.length - maxAvatars
  return (
    <Dropdown>
      <DropdownButton
        as="button"
        aria-label="Show who used it"
        className="flex items-center rounded-full focus:not-data-focus:outline-hidden data-focus:outline-2 data-focus:outline-offset-2 data-focus:outline-blue-500"
      >
        <span className="flex -space-x-1.5">
          {people.slice(0, maxAvatars).map((p) => (
            <Avatar
              key={p.id}
              seed={p.id}
              className="size-6 ring-2 ring-white dark:ring-zinc-900"
            />
          ))}
        </span>
        {more > 0 && (
          <span className="ml-1.5 text-xs/6 font-medium text-zinc-500 dark:text-zinc-400">
            +{more}
          </span>
        )}
      </DropdownButton>
      <DropdownMenu anchor="bottom start" className="max-h-80">
        {people.map((p) => (
          <DropdownItem key={p.id} to={`/admin/users/${p.id}`}>
            <Avatar seed={p.id} className="col-start-1 row-start-1 mr-2 size-5" />
            <DropdownLabel>{p.name}</DropdownLabel>
          </DropdownItem>
        ))}
      </DropdownMenu>
    </Dropdown>
  )
}

function InviteRow({ invite, attributes }: { invite: Invite; attributes: Attribute[] }) {
  const revoke = useMutation(InviteService.method.revokeInvite, {
    onSuccess: () => invalidateService(InviteService),
    onError: (err) => flash.error('Could not revoke invite', err),
  })
  const [label, color] = states[invite.state]
  return (
    <TableRow>
      <TableCell>
        <div className="flex items-center gap-2 font-medium text-zinc-950 dark:text-white">
          {invite.note || invite.email || `Invite ${invite.id}`}
          {invite.state !== InviteState.ACTIVE && <Badge color={color}>{label}</Badge>}
        </div>
        {invite.note && invite.email && (
          <div className="text-zinc-500 dark:text-zinc-400">{invite.email}</div>
        )}
        <GivenAttributes attributes={attributes} values={invite.attributes} />
      </TableCell>
      <TableCell>
        <div className="flex max-w-64 flex-wrap gap-1.5">
          {invite.groups.length === 0 ? (
            <span className="text-zinc-500 dark:text-zinc-400">—</span>
          ) : (
            invite.groups.map((g) => <Badge key={g.id}>{g.name}</Badge>)
          )}
        </div>
      </TableCell>
      <TableCell>
        <div className="flex items-center gap-3">
          <span className="text-zinc-500 tabular-nums dark:text-zinc-400">
            {invite.uses} of {invite.maxUses}
          </span>
          {invite.usedBy.length > 0 && (
            <UsedBy people={invite.usedBy.flatMap(({ user }) => user ?? [])} />
          )}
        </div>
      </TableCell>
      <TableCell className="text-zinc-500 dark:text-zinc-400">
        <When at={invite.expiresAt} />
      </TableCell>
      <TableCell>
        <UserLink user={invite.createdBy} />
      </TableCell>
      <TableCell className="text-right">
        {invite.state === InviteState.ACTIVE && (
          <Button
            plain
            // Keeps rows with a button as short as the ones without.
            className="-my-1.5"
            disabled={revoke.isPending}
            onClick={() => revoke.mutate({ id: invite.id })}
          >
            Revoke
          </Button>
        )}
      </TableCell>
    </TableRow>
  )
}

function InvitesTable({ invites, attributes }: { invites: Invite[]; attributes: Attribute[] }) {
  if (invites.length === 0) {
    return <Empty title="No active invites">Anyone with an invite link can make an account.</Empty>
  }
  return (
    <Table className={tableClass}>
      <TableHead>
        <TableRow>
          <TableHeader>Invite</TableHeader>
          <TableHeader>Groups</TableHeader>
          <TableHeader>Used</TableHeader>
          <TableHeader>Expires</TableHeader>
          <TableHeader>Created by</TableHeader>
          <TableHeader className="relative w-0">
            <span className="sr-only">Actions</span>
          </TableHeader>
        </TableRow>
      </TableHead>
      <TableBody>
        {invites.map((i) => (
          <InviteRow key={String(i.id)} invite={i} attributes={attributes} />
        ))}
      </TableBody>
    </Table>
  )
}

// The most the server takes in one request.
const approvalBatch = 200

function ApproveForm({ onClose, attributes }: { onClose: () => void; attributes: Attribute[] }) {
  const [values, setValues] = useState<Values>({})
  const emails = useEmailList()
  const addBatch = useMutation(InviteService.method.addApprovedEmails)
  const add = useAsyncMutation({
    mutationFn: async (list: string[]) => {
      for (let i = 0; i < list.length; i += approvalBatch) {
        const batch = list.slice(i, i + approvalBatch)
        await addBatch.mutateAsync({ emails: batch, attributes: fromValues(values) })
        // If a later batch fails, only what's left stays in the box.
        emails.remove(batch)
      }
    },
    onSuccess: (_, list) => {
      flash.success(list.length === 1 ? 'Email approved' : `${list.length} emails approved`)
      onClose()
    },
    onSettled: () => invalidateService(InviteService),
  })

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        const list = emails.submit()
        if (list) add.mutate(list)
      }}
    >
      <DialogTitle>Approve emails</DialogTitle>
      <DialogBody>
        <FieldGroup>
          <EmailsField
            label="Emails"
            description="Type them, or paste a list from a spreadsheet or your mail app."
            emails={emails}
            disabled={add.isPending}
            tall
          />
          <AttributeFields attributes={attributes} values={values} onChange={setValues} />
          <FormError error={add.error} />
        </FieldGroup>
      </DialogBody>
      <DialogActions>
        <Button plain onClick={onClose}>
          Cancel
        </Button>
        <Button type="submit" disabled={emails.all.length === 0 || add.isPending}>
          {emails.all.length > 1 ? `Approve ${emails.all.length} emails` : 'Approve'}
        </Button>
      </DialogActions>
    </form>
  )
}

function ApprovedEmailsTable({
  approved,
  search,
  attributes,
}: {
  approved: ApprovedEmail[]
  search: string
  attributes: Attribute[]
}) {
  const remove = useMutation(InviteService.method.removeApprovedEmail, {
    onSuccess: () => invalidateService(InviteService),
    onError: (err) => flash.error('Could not remove email', err),
  })
  if (approved.length === 0) {
    return (
      <Empty title="No approved emails">
        People with an approved email can sign up without a link.
      </Empty>
    )
  }
  const query = search.trim().toLowerCase()
  const rows = approved.filter((a) => a.email.includes(query))
  if (rows.length === 0) {
    return (
      <p className="py-16 text-center text-sm/6 text-zinc-500 dark:text-zinc-400">
        No emails match “{search.trim()}”
      </p>
    )
  }
  return (
    <Table className={tableClass}>
      <TableHead>
        <TableRow>
          <TableHeader>Email</TableHeader>
          <TableHeader>Status</TableHeader>
          <TableHeader>Approved</TableHeader>
          <TableHeader>Approved by</TableHeader>
          <TableHeader className="relative w-0">
            <span className="sr-only">Actions</span>
          </TableHeader>
        </TableRow>
      </TableHead>
      <TableBody>
        {rows.map((a) => (
          <TableRow key={a.email}>
            <TableCell className="font-medium text-zinc-950 dark:text-white">
              {a.email}
              <GivenAttributes attributes={attributes} values={a.attributes} />
            </TableCell>
            <TableCell>
              {a.usedAt ? (
                <span className="flex items-center gap-2">
                  <Badge color="emerald">Signed up</Badge>
                  {a.usedBy && <UserLink user={a.usedBy} />}
                </span>
              ) : (
                <Badge color="amber">Waiting</Badge>
              )}
            </TableCell>
            <TableCell className="text-zinc-500 dark:text-zinc-400">
              <When at={a.createdAt} />
            </TableCell>
            <TableCell>
              <UserLink user={a.createdBy} />
            </TableCell>
            <TableCell className="text-right">
              <Button
                plain
                disabled={remove.isPending}
                onClick={() => remove.mutate({ email: a.email })}
              >
                Remove
              </Button>
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

const tabs = [
  { key: 'links', label: 'Links' },
  { key: 'emails', label: 'Approved emails' },
] as const

export function InvitesPage() {
  const [params, setParams] = useSearchParams()
  const tab = params.get('tab') === 'emails' ? 'emails' : 'links'
  const [adding, setAdding] = useState<'invite' | 'emails' | null>(null)
  const [showClosed, setShowClosed] = useState(false)
  const [search, setSearch] = useState('')
  // Both load up front so switching tabs doesn't flash a spinner.
  const links = useQuery(InviteService.method.listInvites, {})
  const emails = useQuery(InviteService.method.listApprovedEmails, {})
  const attributes = useAttributes().data?.attributes ?? []
  const invites = links.data?.invites ?? []
  const active = invites.filter((i) => i.state === InviteState.ACTIVE)
  const approved = emails.data?.approvedEmails ?? []

  return (
    <PageContentBlock title="Invites · Admin · Wisconsin AUV Auth">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <Heading>Invites</Heading>
        <Button onClick={() => setAdding(tab === 'links' ? 'invite' : 'emails')}>
          <PlusIcon data-slot="icon" />
          {tab === 'links' ? 'New invite' : 'Approve emails'}
        </Button>
      </div>

      {/* The tabs come first and the row is as tall as the search box, so
          nothing moves when the controls beside them change. */}
      <div className="mt-6 flex min-h-9 flex-wrap items-center justify-between gap-4">
        <SegmentedTabs
          options={tabs}
          value={tab}
          onChange={(key) => setParams(key === 'links' ? {} : { tab: key }, { replace: true })}
        />
        {tab === 'links' && invites.length > active.length && (
          <Headless.Field className="flex items-center gap-3">
            <Headless.Label className="text-sm/6 text-zinc-500 select-none dark:text-zinc-400">
              Show closed ({invites.length - active.length})
            </Headless.Label>
            <Switch checked={showClosed} onChange={setShowClosed} />
          </Headless.Field>
        )}
        {tab === 'emails' && approved.length > 10 && (
          <div className="w-full sm:max-w-xs">
            <InputGroup>
              <MagnifyingGlassIcon data-slot="icon" />
              <Input
                type="search"
                aria-label="Search approved emails"
                placeholder="Search"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
              />
            </InputGroup>
          </div>
        )}
      </div>

      {tab === 'links' ? (
        links.isPending ? (
          <Loading />
        ) : links.error ? (
          <QueryError title="Could not load invites" error={links.error} className="mt-6" />
        ) : (
          <InvitesTable invites={showClosed ? invites : active} attributes={attributes} />
        )
      ) : emails.isPending ? (
        <Loading />
      ) : emails.error ? (
        <QueryError title="Could not load approved emails" error={emails.error} className="mt-6" />
      ) : (
        <ApprovedEmailsTable
          approved={approved}
          attributes={attributes}
          // The box is hidden for a short list, so its text can't filter one.
          search={approved.length > 10 ? search : ''}
        />
      )}

      <NewInviteDialog
        open={adding === 'invite'}
        onClose={() => setAdding(null)}
        attributes={attributes}
      />
      <Dialog open={adding === 'emails'} onClose={() => setAdding(null)}>
        <ApproveForm onClose={() => setAdding(null)} attributes={attributes} />
      </Dialog>
    </PageContentBlock>
  )
}
