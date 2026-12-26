import { useQuery } from '@connectrpc/connect-query'
import { Description, Field, Label } from '@wisconsin-auv/ui/Fieldset'
import { Input } from '@wisconsin-auv/ui/Input'
import { Listbox, ListboxLabel, ListboxOption } from '@wisconsin-auv/ui/Listbox'
import {
  AttributeService,
  FieldType,
  type Attribute,
  type AttributeValue,
} from '@/gen/wisconsinauv/auth/v1/attribute_pb'
import { AuditService } from '@/gen/wisconsinauv/auth/v1/audit_pb'
import { InviteService } from '@/gen/wisconsinauv/auth/v1/invite_pb'
import { UserService } from '@/gen/wisconsinauv/auth/v1/user_pb'
import { formatDay } from '@/lib/format'
import { invalidateService } from '@/lib/queryClient'

export const typeLabels: Record<FieldType, string> = {
  [FieldType.UNSPECIFIED]: '',
  [FieldType.TEXT]: 'Text',
  [FieldType.NUMBER]: 'Number',
  [FieldType.BOOLEAN]: 'Yes or no',
  [FieldType.CHOICE]: 'Choice',
  [FieldType.DATE]: 'Date',
}

export function useAttributes() {
  return useQuery(AttributeService.method.listAttributes, {})
}

export function refreshAttributes() {
  return Promise.all(
    [AttributeService, UserService, InviteService, AuditService].map(invalidateService),
  )
}

// Someone's values by attribute ID, as the text a form edits.
export type Values = Record<string, string>

export function toValues(values: AttributeValue[]): Values {
  return Object.fromEntries(values.map((v) => [v.attributeId, v.value]))
}

export function fromValues(values: Values) {
  return Object.entries(values).map(([attributeId, value]) => ({ attributeId, value }))
}

export function formatValue(attribute: Attribute, value = ''): string {
  if (attribute.type === FieldType.BOOLEAN && value) return value === 'true' ? 'Yes' : 'No'
  if (attribute.type === FieldType.DATE && value) return formatDay(value)
  return value
}

// What an invite or approved email gives, under its name in a table.
export function GivenAttributes({
  attributes,
  values,
}: {
  attributes: Attribute[]
  values: AttributeValue[]
}) {
  const given = toValues(values)
  const text = attributes
    .filter((a) => given[a.id])
    .map((a) => `${a.label}: ${formatValue(a, given[a.id])}`)
  if (text.length === 0) return null
  return <div className="font-normal text-zinc-500 dark:text-zinc-400">{text.join(' · ')}</div>
}

function ValueControl({
  attribute,
  value,
  onChange,
}: {
  attribute: Attribute
  value: string
  onChange: (value: string) => void
}) {
  const { type, choices } = attribute
  if (type === FieldType.BOOLEAN || type === FieldType.CHOICE) {
    const options = type === FieldType.BOOLEAN ? ['true', 'false'] : choices
    return (
      <Listbox value={value} onChange={onChange}>
        {['', ...options].map((option) => (
          <ListboxOption key={option} value={option}>
            <ListboxLabel>{formatValue(attribute, option) || 'Not set'}</ListboxLabel>
          </ListboxOption>
        ))}
      </Listbox>
    )
  }
  return (
    <Input
      type={type === FieldType.NUMBER ? 'number' : type === FieldType.DATE ? 'date' : 'text'}
      step={type === FieldType.NUMBER ? 'any' : undefined}
      maxLength={type === FieldType.TEXT ? 500 : undefined}
      autoComplete="off"
      value={value}
      onChange={(e) => onChange(e.target.value)}
    />
  )
}

export function AttributeFields({
  attributes,
  values,
  onChange,
}: {
  attributes: Attribute[]
  values: Values
  onChange: (values: Values) => void
}) {
  return attributes.map((a) => (
    <Field key={a.id}>
      <Label>{a.label}</Label>
      {a.description && <Description>{a.description}</Description>}
      <ValueControl
        attribute={a}
        value={values[a.id] ?? ''}
        onChange={(value) => onChange({ ...values, [a.id]: value })}
      />
    </Field>
  ))
}
