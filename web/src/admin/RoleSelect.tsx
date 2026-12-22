import { Select } from '@/components/ui/Select'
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
    <Select value={value} onChange={(e) => onChange(e.target.value)}>
      <option value="">No role</option>
      {offeredRoles(roles, [current]).map((r) => (
        <option key={r.key} value={r.key}>
          {r.removed ? `${r.label} (removed)` : r.label}
        </option>
      ))}
    </Select>
  )
}
