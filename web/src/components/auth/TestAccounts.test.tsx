import { Code, ConnectError, createRouterTransport } from '@connectrpc/connect'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import App from '@/App'
import { AuthService } from '@/gen/wisconsinauv/auth/v1/auth_pb'
import { TestAccountService } from '@/gen/wisconsinauv/auth/v1/test_account_pb'
import { leaveTo } from '@/lib/leave'
import { queryClient } from '@/lib/queryClient'
import { router } from '@/router'

vi.mock('@/lib/leave', () => ({ leaveTo: vi.fn() }))

const next = '/authorize/continue?request=1'
const toKrill = `/login?next=${encodeURIComponent(next)}`

const krillRoles = [
  { key: 'labeler', label: 'Labeler', permissions: ['View videos', 'Label clips'] },
  { key: 'developer', label: 'Developer' },
  { key: 'admin', label: 'Admin' },
]

function setup({ enabled = true, refuse = false } = {}) {
  let signedIn = false
  const listed = vi.fn()
  const signedInAs = vi.fn()
  const transport = createRouterTransport(({ service }) => {
    service(AuthService, {
      getSession: () => ({
        user: signedIn ? { id: '1', name: 'Josh Giddey', emailVerified: true } : undefined,
        testAccountsEnabled: enabled,
        authUrl: window.location.origin,
        idUrl: 'https://id.test',
      }),
      getWaitingApp: () => ({ app: { id: 'krill', name: 'Krill' } }),
    })
    service(TestAccountService, {
      listTestRoles: ({ requestId }) => {
        listed(requestId)
        return requestId
          ? { app: { id: 'krill', name: 'Krill' }, roles: krillRoles }
          : {
              app: { id: 'site', name: 'Wisconsin AUV Auth', internal: true },
              roles: [
                { key: 'user', label: 'User' },
                { key: 'admin', label: 'Admin' },
              ],
            }
      },
      signInAsTestAccount: ({ requestId, access, newPerson }) => {
        if (refuse) throw new ConnectError('it is deactivated', Code.PermissionDenied)
        signedInAs({ requestId, allowed: access?.allowed, roles: access?.roleKeys, newPerson })
        signedIn = true
        return {}
      },
    })
  })
  render(<App transport={transport} />)
  return { listed, signedInAs }
}

const krill = { requestId: '1', allowed: true, newPerson: false }

describe('TestAccounts', () => {
  beforeEach(() => router.navigate(toKrill))
  afterEach(() => {
    cleanup()
    vi.mocked(leaveTo).mockClear()
    queryClient.clear()
  })

  it.each([
    ['Labeler', { ...krill, roles: ['labeler'] }],
    ['Admin', { ...krill, roles: ['admin'] }],
    ['No role', { ...krill, roles: [] }],
    ['No access', { ...krill, allowed: false, roles: [] }],
  ])('signs in as %s and goes back to the app', async (name, want) => {
    const { signedInAs } = setup()
    fireEvent.click(await screen.findByRole('button', { name: `Sign in as ${name}` }))
    await waitFor(() => expect(leaveTo).toHaveBeenCalledWith(next))
    expect(signedInAs).toHaveBeenCalledExactlyOnceWith(want)
  })

  it('combines roles', async () => {
    const { signedInAs } = setup()
    fireEvent.click(await screen.findByRole('switch', { name: 'Combine roles' }))
    expect(screen.getByRole('button', { name: 'Pick roles' })).toBeDisabled()
    for (const name of ['Labeler', 'Developer', 'Admin', 'Developer']) {
      fireEvent.click(screen.getByRole('checkbox', { name }))
    }
    fireEvent.click(screen.getByRole('button', { name: 'Sign in with 2 roles' }))
    await waitFor(() =>
      expect(signedInAs).toHaveBeenCalledWith({ ...krill, roles: ['labeler', 'admin'] }),
    )
  })

  it('signs in as someone new', async () => {
    const { signedInAs } = setup()
    fireEvent.click(await screen.findByRole('switch', { name: 'New person' }))
    fireEvent.click(screen.getByRole('button', { name: 'Sign in as Labeler' }))
    await waitFor(() =>
      expect(signedInAs).toHaveBeenCalledWith({ ...krill, roles: ['labeler'], newPerson: true }),
    )
  })

  it('has this site’s own roles when no app is waiting', async () => {
    await router.navigate('/login')
    setup()
    expect(await screen.findByRole('button', { name: 'Sign in as User' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Sign in as No role' })).not.toBeInTheDocument()
    expect(screen.queryByRole('switch', { name: 'Combine roles' })).not.toBeInTheDocument()
  })

  it('says why it couldn’t sign in, and can be tried again', async () => {
    setup({ refuse: true })
    fireEvent.click(await screen.findByRole('button', { name: 'Sign in as Labeler' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('It is deactivated')
    expect(screen.getByRole('button', { name: 'Sign in as Labeler' })).toBeEnabled()
    expect(leaveTo).not.toHaveBeenCalled()
  })

  it('is only there when the server has it on', async () => {
    const { listed } = setup({ enabled: false })
    expect(await screen.findByRole('heading', { name: 'Sign in to Krill' })).toBeInTheDocument()
    expect(screen.queryByRole('heading', { name: 'Test accounts' })).not.toBeInTheDocument()
    expect(listed).not.toHaveBeenCalled()
  })
})
