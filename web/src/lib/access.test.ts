import { create, type MessageInitShape } from '@bufbuild/protobuf'
import { describe, expect, it } from 'vitest'
import {
  AccessSchema,
  AccessSource,
  GroupGrantSchema,
  RoleSchema,
} from '@/gen/wisconsinauv/auth/v1/access_pb'
import { accessSentence, inheritedAccess, offeredRoles } from './access'

const labeler = create(RoleSchema, { key: 'labeler', label: 'Labeler' })
const viewer = create(RoleSchema, { key: 'viewer', label: 'Viewer', removed: true })
const admin = create(RoleSchema, { key: 'admin', label: 'Admin' })

const grant = (name: string, roleKey = '') =>
  create(GroupGrantSchema, { group: { id: name, name }, roleKey })
const leads = grant('Leads', 'admin')
const software = grant('Software')

describe('accessSentence', () => {
  it.each<[string, MessageInitShape<typeof AccessSchema>]>([
    [
      'Admin, from Leads',
      { allowed: true, roles: [admin], source: AccessSource.GROUPS, groups: [leads] },
    ],
    [
      'Labeler and Admin, from Leads and Labelers',
      {
        allowed: true,
        roles: [labeler, admin],
        source: AccessSource.GROUPS,
        groups: [leads, software, grant('Labelers', 'labeler')],
      },
    ],
    [
      'Can use it, from Software',
      { allowed: true, source: AccessSource.GROUPS, groups: [software] },
    ],
    [
      'Labeler, their own setting',
      { allowed: true, roles: [labeler], source: AccessSource.OWN, groups: [leads] },
    ],
    ['No access, their own setting', { source: AccessSource.OWN, groups: [leads] }],
    [
      'Labeler, open to everyone',
      { allowed: true, roles: [labeler], source: AccessSource.EVERYONE },
    ],
    ['Can use it, open to everyone', { allowed: true, source: AccessSource.EVERYONE }],
    ['No access, their account is deactivated', { source: AccessSource.DEACTIVATED }],
    ['No access', { source: AccessSource.NONE }],
  ])('says %s', (sentence, access) => {
    expect(accessSentence(create(AccessSchema, access))).toBe(sentence)
  })
})

describe('inheritedAccess', () => {
  const app = { open: true, defaultRoleKey: 'labeler', roles: [labeler, admin] }

  it('uses groups before the app being open', () => {
    expect(accessSentence(inheritedAccess([leads], app))).toBe('Admin, from Leads')
    expect(accessSentence(inheritedAccess([], app))).toBe('Labeler, open to everyone')
    expect(accessSentence(inheritedAccess([], { ...app, open: false }))).toBe('No access')
  })
})

describe('offeredRoles', () => {
  it('offers a removed role only to someone who has it', () => {
    const roles = [labeler, admin, viewer]
    expect(offeredRoles(roles, [])).toEqual([labeler, admin])
    expect(offeredRoles(roles, ['viewer'])).toEqual(roles)
  })
})
