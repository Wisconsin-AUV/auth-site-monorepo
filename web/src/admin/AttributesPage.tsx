import { useMutation } from '@connectrpc/connect-query'
import {
  EllipsisHorizontalIcon,
  PencilSquareIcon,
  PlusIcon,
  TrashIcon,
} from '@heroicons/react/20/solid'
import { Badge } from '@wisconsin-auv/ui/Badge'
import { Button } from '@wisconsin-auv/ui/Button'
import { FormError, QueryError } from '@wisconsin-auv/ui/Callout'
import { ConfirmAlert } from '@wisconsin-auv/ui/ConfirmAlert'
import { Dialog, DialogActions, DialogBody, DialogTitle } from '@wisconsin-auv/ui/Dialog'
import {
  Dropdown,
  DropdownButton,
  DropdownDivider,
  DropdownItem,
  DropdownLabel,
  DropdownMenu,
} from '@wisconsin-auv/ui/Dropdown'
import { Description, Field, FieldGroup, Label } from '@wisconsin-auv/ui/Fieldset'
import { Heading } from '@wisconsin-auv/ui/Heading'
import { Input } from '@wisconsin-auv/ui/Input'
import { Listbox, ListboxLabel, ListboxOption } from '@wisconsin-auv/ui/Listbox'
import { PageSpinner } from '@wisconsin-auv/ui/LoadingSpinner'
import PageContentBlock from '@wisconsin-auv/ui/PageContentBlock'
import { Switch } from '@wisconsin-auv/ui/Switch'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@wisconsin-auv/ui/Table'
import { Code, Text } from '@wisconsin-auv/ui/Text'
import { Textarea } from '@wisconsin-auv/ui/Textarea'
import { flash } from '@wisconsin-auv/ui/flash'
import { useState } from 'react'
import {
  AttributeService,
  FieldType,
  type Attribute,
} from '@/gen/wisconsinauv/auth/v1/attribute_pb'
import { formatNumber, plural } from '@/lib/format'
import { refreshAttributes, typeLabels, useAttributes } from './attributes'

const types = [
  FieldType.TEXT,
  FieldType.NUMBER,
  FieldType.DATE,
  FieldType.CHOICE,
  FieldType.BOOLEAN,
]

function suggestKey(label: string) {
  return label
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '_')
    .replace(/^[^a-z]+|_$/g, '')
    .slice(0, 63)
}

function AttributeForm({ existing, onClose }: { existing?: Attribute; onClose: () => void }) {
  const [label, setLabel] = useState(existing?.label ?? '')
  // Follows the name until it's typed in.
  const [typedKey, setKey] = useState(existing?.key)
  const [description, setDescription] = useState(existing?.description ?? '')
  const [type, setType] = useState(existing?.type ?? FieldType.TEXT)
  const [choiceText, setChoiceText] = useState(existing?.choices.join('\n') ?? '')
  const [shared, setShared] = useState(existing?.shared ?? false)
  const key = typedKey ?? suggestKey(label)

  const onSuccess = async () => {
    await refreshAttributes()
    onClose()
  }
  const create = useMutation(AttributeService.method.createAttribute, { onSuccess })
  const update = useMutation(AttributeService.method.updateAttribute, { onSuccess })

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        const choices =
          type === FieldType.CHOICE
            ? choiceText
                .split('\n')
                .map((c) => c.trim())
                .filter(Boolean)
            : []
        if (existing) update.mutate({ id: existing.id, label, description, choices, shared })
        else create.mutate({ key, label, description, type, choices, shared })
      }}
    >
      <DialogTitle>{existing ? 'Edit attribute' : 'New attribute'}</DialogTitle>
      <DialogBody>
        <FieldGroup>
          <Field>
            <Label>Name</Label>
            <Input
              value={label}
              onChange={(e) => setLabel(e.target.value)}
              autoComplete="off"
              placeholder="Graduation year"
              required
              maxLength={60}
            />
          </Field>
          {!existing && (
            <div className="grid grid-cols-1 gap-6 sm:grid-cols-2">
              <Field>
                <Label>Type</Label>
                <Listbox value={type} onChange={setType}>
                  {types.map((t) => (
                    <ListboxOption key={t} value={t}>
                      <ListboxLabel>{typeLabels[t]}</ListboxLabel>
                    </ListboxOption>
                  ))}
                </Listbox>
              </Field>
              <Field>
                <Label>Key</Label>
                <Input
                  value={key}
                  onChange={(e) => setKey(e.target.value)}
                  autoComplete="off"
                  spellCheck={false}
                  placeholder="graduation_year"
                  required
                  maxLength={63}
                />
              </Field>
              <Text className="sm:col-span-2">
                The key is what apps call it. You can’t change the type or key later.
              </Text>
            </div>
          )}
          {type === FieldType.CHOICE && (
            <Field>
              <Label>Choices</Label>
              <Textarea
                rows={4}
                value={choiceText}
                onChange={(e) => setChoiceText(e.target.value)}
                placeholder="One per line"
                required
              />
            </Field>
          )}
          <Field>
            <Label>Description</Label>
            <Input
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              autoComplete="off"
              placeholder="Optional"
              maxLength={200}
            />
          </Field>
          <Field className="flex items-center justify-between gap-8">
            <div>
              <Label>Share with apps</Label>
              <Description>Apps can read it for the people who use them.</Description>
            </div>
            <Switch checked={shared} onChange={setShared} />
          </Field>
          <FormError error={create.error ?? update.error} />
        </FieldGroup>
      </DialogBody>
      <DialogActions>
        <Button plain onClick={onClose}>
          Cancel
        </Button>
        <Button type="submit" disabled={create.isPending || update.isPending}>
          {existing ? 'Save' : 'Create attribute'}
        </Button>
      </DialogActions>
    </form>
  )
}

function AttributeMenu({ attribute }: { attribute: Attribute }) {
  const [dialog, setDialog] = useState<'edit' | 'delete' | null>(null)
  const close = () => setDialog(null)
  const remove = useMutation(AttributeService.method.deleteAttribute, {
    onSuccess: async () => {
      await refreshAttributes()
      flash.success(`${attribute.label} deleted`)
    },
  })
  return (
    <>
      <Dropdown>
        <DropdownButton plain aria-label={`Options for ${attribute.label}`}>
          <EllipsisHorizontalIcon data-slot="icon" />
        </DropdownButton>
        <DropdownMenu anchor="bottom end">
          <DropdownItem onClick={() => setDialog('edit')}>
            <PencilSquareIcon data-slot="icon" />
            <DropdownLabel>Edit</DropdownLabel>
          </DropdownItem>
          <DropdownDivider />
          <DropdownItem onClick={() => setDialog('delete')}>
            <TrashIcon data-slot="icon" />
            <DropdownLabel>Delete</DropdownLabel>
          </DropdownItem>
        </DropdownMenu>
      </Dropdown>
      <Dialog open={dialog === 'edit'} onClose={close}>
        <AttributeForm existing={attribute} onClose={close} />
      </Dialog>
      <ConfirmAlert
        open={dialog === 'delete'}
        onClose={() => {
          close()
          remove.reset()
        }}
        onConfirm={() => remove.mutate({ id: attribute.id })}
        busy={remove.isPending}
        error={remove.error}
        title={`Delete ${attribute.label}?`}
        description={
          attribute.userCount > 0
            ? `This also deletes it for the ${plural(attribute.userCount, 'person', 'people')} who have it. You can’t undo this.`
            : 'Nobody has it set.'
        }
        confirmLabel="Delete attribute"
      />
    </>
  )
}

export function AttributesPage() {
  const { data, isPending, error } = useAttributes()
  const [creating, setCreating] = useState(false)
  const close = () => setCreating(false)

  return (
    <PageContentBlock title="Attributes · Admin · Wisconsin AUV Auth">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <Heading>Attributes</Heading>
          <Text className="mt-1">
            What you keep track of about people. Only admins see these, and apps if you share them.
          </Text>
        </div>
        <Button onClick={() => setCreating(true)}>
          <PlusIcon data-slot="icon" />
          New attribute
        </Button>
      </div>

      {isPending ? (
        <PageSpinner />
      ) : error ? (
        <QueryError title="Could not load attributes" error={error} className="mt-8" />
      ) : data.attributes.length === 0 ? (
        <p className="py-10 text-center text-sm/6 text-zinc-500 dark:text-zinc-400">
          No attributes yet
        </p>
      ) : (
        <Table className="mt-8 [--gutter:--spacing(6)] lg:[--gutter:--spacing(10)]">
          <TableHead>
            <TableRow>
              <TableHeader>Attribute</TableHeader>
              <TableHeader>Key</TableHeader>
              <TableHeader>Type</TableHeader>
              <TableHeader>Apps</TableHeader>
              <TableHeader className="text-right">People</TableHeader>
              <TableHeader className="relative w-0">
                <span className="sr-only">Actions</span>
              </TableHeader>
            </TableRow>
          </TableHead>
          <TableBody>
            {data.attributes.map((a) => (
              <TableRow key={a.id}>
                <TableCell>
                  <div className="font-medium text-zinc-950 dark:text-white">{a.label}</div>
                  {a.description && (
                    <div className="text-zinc-500 dark:text-zinc-400">{a.description}</div>
                  )}
                </TableCell>
                <TableCell>
                  <Code>{a.key}</Code>
                </TableCell>
                <TableCell className="text-zinc-500 dark:text-zinc-400">
                  {typeLabels[a.type]}
                </TableCell>
                <TableCell>
                  {a.shared ? <Badge color="sky">Shared</Badge> : <Badge>Hidden</Badge>}
                </TableCell>
                <TableCell className="text-right tabular-nums">
                  {formatNumber(a.userCount)}
                </TableCell>
                <TableCell>
                  <AttributeMenu attribute={a} />
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
      <Dialog open={creating} onClose={close}>
        <AttributeForm onClose={close} />
      </Dialog>
    </PageContentBlock>
  )
}
