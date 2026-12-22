import { createConnectQueryKey } from '@connectrpc/connect-query'
import type { DescService } from '@bufbuild/protobuf'
import { QueryClient } from '@tanstack/react-query'
import { AccessService } from '@/gen/wisconsinauv/auth/v1/access_pb'
import { AppService } from '@/gen/wisconsinauv/auth/v1/app_pb'
import { AuditService } from '@/gen/wisconsinauv/auth/v1/audit_pb'
import { AuthService } from '@/gen/wisconsinauv/auth/v1/auth_pb'
import { GroupService } from '@/gen/wisconsinauv/auth/v1/group_pb'
import { UserService } from '@/gen/wisconsinauv/auth/v1/user_pb'

export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      refetchOnWindowFocus: false,
      retry: 1,
      // Long enough that opening a page uses what pointing at its link loaded. Changes made here
      // reload what they affect right away.
      staleTime: 10_000,
      // Pages opened before show at once while they refresh.
      gcTime: 30 * 60_000,
    },
  },
})

export function invalidateService(schema: DescService) {
  return queryClient.invalidateQueries({
    queryKey: createConnectQueryKey({ schema, cardinality: undefined }),
  })
}

// Who can use what depends on apps, groups, and people together, including for
// the person making the change, so changing any of them reloads all of them.
export function refreshAccess() {
  return Promise.all(
    [AppService, GroupService, AccessService, UserService, AuthService, AuditService].map(
      invalidateService,
    ),
  )
}
