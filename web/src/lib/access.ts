import { create, type MessageInitShape } from '@bufbuild/protobuf'
import {
  AccessSchema,
  AccessSource,
  type Access,
  type GroupGrant,
  type Role,
} from '@/gen/wisconsinauv/auth/v1/access_pb'
import type { GetAppResponse } from '@/gen/wisconsinauv/auth/v1/app_pb'

const list = new Intl.ListFormat('en', { type: 'conjunction' })

function source(access: Access): string {
  switch (access.source) {
    case AccessSource.DEACTIVATED:
      return 'their account is deactivated'
    case AccessSource.OWN:
      return 'their own setting'
    case AccessSource.GROUPS: {
      // A group that only opens the app isn't why someone has a role in it.
      const giving = access.groups.filter((g) => access.roles.length === 0 || g.roleKey !== '')
      return `from ${list.format(giving.map((g) => g.group?.name ?? 'a group'))}`
    }
    case AccessSource.EVERYONE:
      return 'open to everyone'
    default:
      return ''
  }
}

// What someone can do in an app and why, like "Admin" and "from Leads". The
// reason is empty when nothing gives them access.
export function describeAccess(access: Access): { result: string; reason: string } {
  const roles = access.roles.map((r) => r.label)
  const result = !access.allowed
    ? 'No access'
    : roles.length === 0
      ? 'Can use it'
      : list.format(roles)
  return { result, reason: source(access) }
}

export function accessSentence(access: Access): string {
  const { result, reason } = describeAccess(access)
  return reason ? `${result}, ${reason}` : result
}

// What someone would have without their own setting, by the same rules as the API.
export function inheritedAccess(
  groups: GroupGrant[],
  app: Pick<GetAppResponse, 'open' | 'defaultRoleKey' | 'roles'>,
): Access {
  const having = (keys: string[]) => app.roles.filter((r) => keys.includes(r.key))
  const access: MessageInitShape<typeof AccessSchema> =
    groups.length > 0
      ? { allowed: true, source: AccessSource.GROUPS, roles: having(groups.map((g) => g.roleKey)) }
      : app.open
        ? { allowed: true, source: AccessSource.EVERYONE, roles: having([app.defaultRoleKey]) }
        : { source: AccessSource.NONE }
  return create(AccessSchema, { ...access, groups })
}

// The roles to offer someone who has the ones in held. A removed role can be
// kept, but not newly given.
export function offeredRoles(roles: Role[], held: string[]): Role[] {
  return roles.filter((r) => !r.removed || held.includes(r.key))
}
