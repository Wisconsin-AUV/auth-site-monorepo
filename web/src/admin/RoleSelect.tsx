import { Listbox, ListboxLabel, ListboxOption } from '@wisconsin-auv/ui/Listbox'
import type { Role } from '@/gen/wisconsinauv/auth/v1/access_pb'
import { offeredRoles } from '@/lib/access'

// RoleSelect picks one role or none. current is the one already given, which
// stays on offer after the app removes it.
export function RoleSelect({
  roles,
  current,
  value,
  onChange,
}: {
  roles: Role[]
  current: string
  value: string
  onChange: (key: string) => void
}) {
  return (
    <Listbox value={value} onChange={onChange}>
      <ListboxOption value="">
        <ListboxLabel>No role</ListboxLabel>
      </ListboxOption>
      {offeredRoles(roles, [current]).map((r) => (
        <ListboxOption key={r.key} value={r.key}>
          <ListboxLabel>{r.removed ? `${r.label} (removed)` : r.label}</ListboxLabel>
        </ListboxOption>
      ))}
    </Listbox>
  )
}
