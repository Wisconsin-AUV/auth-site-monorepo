import { fromJsonString } from '@bufbuild/protobuf'
import { createConnectQueryKey } from '@connectrpc/connect-query'
import { AuthService, GetSessionResponseSchema } from '@/gen/wisconsinauv/auth/v1/auth_pb'
import { queryClient } from './queryClient'
import { transport } from './transport'

const queryKey = createConnectQueryKey({
  schema: AuthService.method.getSession,
  input: {},
  transport,
  cardinality: 'finite',
})

// The API puts the session in the page, so the first render already knows who's signed in. The dev
// server doesn't, and then useSession asks for it. This runs on import because the router starts
// loading the first page as soon as it's made.
const json = document.getElementById('session')?.textContent
if (json) {
  queryClient.setQueryData(
    queryKey,
    fromJsonString(GetSessionResponseSchema, json, { ignoreUnknownFields: true }),
  )
}

export function currentSession() {
  return queryClient.getQueryData(queryKey)
}
