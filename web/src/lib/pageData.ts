import type { DescMessage, DescMethodUnary, MessageInitShape } from '@bufbuild/protobuf'
import { createInfiniteQueryOptions, createQueryOptions } from '@connectrpc/connect-query'
import type { LoaderFunction } from 'react-router'
import { AccessService } from '@/gen/wisconsinauv/auth/v1/access_pb'
import { AdminService } from '@/gen/wisconsinauv/auth/v1/admin_pb'
import { AppService } from '@/gen/wisconsinauv/auth/v1/app_pb'
import { AttributeService } from '@/gen/wisconsinauv/auth/v1/attribute_pb'
import { AuditService } from '@/gen/wisconsinauv/auth/v1/audit_pb'
import { DatabaseService } from '@/gen/wisconsinauv/auth/v1/database_pb'
import { GroupService } from '@/gen/wisconsinauv/auth/v1/group_pb'
import { InviteService } from '@/gen/wisconsinauv/auth/v1/invite_pb'
import { PasskeyService } from '@/gen/wisconsinauv/auth/v1/passkey_pb'
import { PreferenceService } from '@/gen/wisconsinauv/auth/v1/preference_pb'
import { SessionService } from '@/gen/wisconsinauv/auth/v1/session_pb'
import { SigningKeyService } from '@/gen/wisconsinauv/auth/v1/signing_key_pb'
import { UserService } from '@/gen/wisconsinauv/auth/v1/user_pb'
import { currentSession } from './pageSession'
import { queryClient } from './queryClient'
import { onSite } from './site'
import { transport } from './transport'

function load<I extends DescMessage, O extends DescMessage>(
  method: DescMethodUnary<I, O>,
  input: MessageInitShape<I>,
) {
  void queryClient.prefetchQuery(createQueryOptions(method, input, { transport }))
}

// Starts asking for what a page shows while its code loads. The page still asks for itself, so
// leaving something out only makes it slower, and nothing waits for this or shows its errors.
function loader(who: 'anyone' | 'admin', start: (id: string) => void): LoaderFunction {
  return ({ params }) => {
    const session = currentSession()
    const allowed = who === 'admin' ? session?.user?.admin : session?.user
    if (session && allowed && onSite(session, 'id')) start(params.id ?? '')
    return null
  }
}

export const auditPages = {
  pageParamKey: 'pageToken',
  getNextPageParam: (p: { nextPageToken: string }) => p.nextPageToken || undefined,
} as const

export function userActivity(id: string) {
  return { targetType: 'user', targetId: id, pageSize: 20 }
}

export const pageData = {
  myApps: loader('anyone', () => load(AppService.method.listMyApps, {})),
  account: loader('anyone', () => {
    load(SessionService.method.listMySessions, {})
    load(PasskeyService.method.listMyPasskeys, {})
    load(PreferenceService.method.listMyPreferences, {})
  }),
  users: loader('admin', () => {
    load(UserService.method.listUsers, {})
    load(AttributeService.method.listAttributes, {})
  }),
  user: loader('admin', (id) => {
    load(UserService.method.listUsers, {})
    load(AttributeService.method.listAttributes, {})
    load(AccessService.method.listUserAccess, { userId: id })
    load(SessionService.method.listSessions, { userId: id })
    load(UserService.method.listUserPasskeys, { userId: id })
    load(AuditService.method.listAuditLog, userActivity(id))
  }),
  attributes: loader('admin', () => load(AttributeService.method.listAttributes, {})),
  groups: loader('admin', () => load(GroupService.method.listGroups, {})),
  group: loader('admin', (id) => load(GroupService.method.getGroup, { id })),
  apps: loader('admin', () => load(AppService.method.listApps, {})),
  app: loader('admin', (id) => load(AppService.method.getApp, { id })),
  invites: loader('admin', () => {
    load(InviteService.method.listInvites, {})
    load(InviteService.method.listApprovedEmails, {})
    load(AttributeService.method.listAttributes, {})
  }),
  sessions: loader('admin', () => load(SessionService.method.listSessions, {})),
  audit: loader('admin', () => {
    load(AuditService.method.listAuditFilters, {})
    void queryClient.prefetchInfiniteQuery(
      createInfiniteQueryOptions(
        AuditService.method.listAuditLog,
        { actorId: '', actionPrefix: '', pageToken: '' },
        { transport, ...auditPages },
      ),
    )
  }),
  settings: loader('admin', () => load(AdminService.method.listSettings, {})),
  signingKeys: loader('admin', () => load(SigningKeyService.method.listSigningKeys, {})),
  database: loader('admin', () => {
    load(DatabaseService.method.getDatabase, {})
    load(DatabaseService.method.listBackups, {})
  }),
}
