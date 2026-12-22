import { Code, ConnectError, type Interceptor } from '@connectrpc/connect'
import { createConnectTransport } from '@connectrpc/connect-web'
import { AuthService, ConfirmationRequiredSchema } from '@/gen/wisconsinauv/auth/v1/auth_pb'
import { askToConfirm } from './confirm'
import { invalidateService } from './queryClient'

// A session can expire or be revoked mid-use. Refetching it sends the user
// back to the login page.
const refetchSessionOnUnauthenticated: Interceptor = (next) => async (req) => {
  try {
    return await next(req)
  } catch (err) {
    if (
      err instanceof ConnectError &&
      err.code === Code.Unauthenticated &&
      req.service.typeName !== AuthService.typeName
    ) {
      void invalidateService(AuthService)
    }
    throw err
  }
}

// Sensitive changes need a recent password or sign-in. This asks for one and
// tries again, so pages don't have to.
const confirmAndRetry: Interceptor = (next) => async (req) => {
  try {
    return await next(req)
  } catch (err) {
    if (
      !(err instanceof ConnectError) ||
      err.findDetails(ConfirmationRequiredSchema).length === 0
    ) {
      throw err
    }
    if (!(await askToConfirm())) throw new ConnectError('cancelled', Code.Canceled)
    return await next(req)
  }
}

export const interceptors = [refetchSessionOnUnauthenticated, confirmAndRetry]

export const transport = createConnectTransport({
  baseUrl: window.location.origin,
  interceptors,
})
