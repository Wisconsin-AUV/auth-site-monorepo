import { timestampFromMs } from '@bufbuild/protobuf/wkt'
import { Code, ConnectError, createRouterTransport } from '@connectrpc/connect'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AuthService } from '@/gen/wisconsinauv/auth/v1/auth_pb'
import { DatabaseService } from '@/gen/wisconsinauv/auth/v1/database_pb'
import { InviteService } from '@/gen/wisconsinauv/auth/v1/invite_pb'
import { SessionService } from '@/gen/wisconsinauv/auth/v1/session_pb'
import { UserService } from '@/gen/wisconsinauv/auth/v1/user_pb'
import { leaveTo } from '@/lib/leave'
import { queryClient } from '@/lib/queryClient'
import { router } from '@/router'
import App from './App'

vi.mock('@/lib/leave', () => ({ leaveTo: vi.fn() }))

const ada = { id: '1', name: 'Ada Lovelace', username: 'ada', email: 'ada@wisc.edu' }
const grace = { id: '2', name: 'Grace Hopper', username: 'grace', email: 'grace@wisc.edu' }

function transport({
  signedIn = false,
  admin = false,
  emailVerified = true,
  signupEnabled = true,
  inviteAdmin = false,
  backupHour = -1,
  listUsers = vi.fn(),
  updateUser = vi.fn(),
} = {}) {
  let signedInAt = timestampFromMs(1000)
  return createRouterTransport(({ service }) => {
    service(AuthService, {
      getSession: () => ({
        user: signedIn ? { ...ada, admin, emailVerified } : undefined,
        signedInAt: signedIn ? signedInAt : undefined,
        signupEnabled,
        emailVerificationRequired: true,
        emailCodesEnabled: true,
      }),
      sendVerificationCode: () => ({}),
      requestSignInCode: () => ({}),
      signInWithCode: (req) => {
        if (req.code !== '123456') {
          throw new ConnectError('that code is incorrect or has expired', Code.InvalidArgument)
        }
        return {}
      },
      logout: () => {
        signedIn = false
        return {}
      },
      login: (req) => {
        if (req.password === 'right') {
          signedIn = true
          signedInAt = timestampFromMs(2000)
          return {}
        }
        throw new ConnectError('incorrect username or password', Code.Unauthenticated)
      },
    })
    service(SessionService, { listMySessions: () => ({ sessions: [] }) })
    service(UserService, {
      listUsers: () => {
        listUsers()
        return { users: [{ ...ada, admin: true }, grace] }
      },
      updateUser: (req) => {
        updateUser({ id: req.id, admin: req.admin, disabled: req.disabled })
        return {}
      },
    })
    service(InviteService, {
      checkInvite: (req) => ({ valid: req.token === 'good', admin: inviteAdmin }),
    })
    service(DatabaseService, {
      getDatabase: () => ({ serverVersion: '17.2' }),
      listBackups: () => ({
        schedule: { hour: backupHour, keep: 7, timeZone: 'UTC' },
        unavailable: 'no bucket is set up',
      }),
    })
  })
}

describe('App', () => {
  afterEach(async () => {
    cleanup()
    vi.mocked(leaveTo).mockClear()
    queryClient.clear()
    await router.navigate('/')
  })

  it('sends signed-out users to the login page', async () => {
    render(<App transport={transport()} />)
    expect(await screen.findByRole('heading', { name: 'Sign in' })).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/login')
    expect(router.state.location.search).toBe('')
  })

  it('remembers the page a signed-out user asked for', async () => {
    await router.navigate('/admin/invites?tab=emails')
    render(<App transport={transport()} />)
    expect(await screen.findByRole('heading', { name: 'Sign in' })).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/login')
    expect(new URLSearchParams(router.state.location.search).get('next')).toBe(
      '/admin/invites?tab=emails',
    )
  })

  it('sends a signed-in user on to the page in next', async () => {
    await router.navigate('/login?next=%2Fadmin%2Fusers')
    render(<App transport={transport({ signedIn: true, admin: true })} />)
    expect(await screen.findByRole('heading', { name: 'Users' })).toBeInTheDocument()
  })

  it('opens the account page, without admin links, for a non-admin', async () => {
    render(<App transport={transport({ signedIn: true })} />)
    expect(await screen.findByRole('heading', { name: 'Account' })).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/account')
    expect(screen.queryByRole('link', { name: 'Admin' })).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Account menu' }))
    expect(await screen.findByRole('menuitem', { name: 'Sign out' })).toBeInTheDocument()
    expect(screen.queryByRole('menuitem', { name: 'Admin' })).not.toBeInTheDocument()
  })

  it.each(['/admin', '/admin/users', '/admin/settings'])(
    'keeps a non-admin out of %s',
    async (path) => {
      const listUsers = vi.fn()
      await router.navigate(path)
      render(<App transport={transport({ signedIn: true, listUsers })} />)
      expect(await screen.findByRole('heading', { name: 'Account' })).toBeInTheDocument()
      expect(router.state.location.pathname).toBe('/account')
      expect(listUsers).not.toHaveBeenCalled()
    },
  )

  it('opens the admin panel on users for an admin', async () => {
    await router.navigate('/admin')
    render(<App transport={transport({ signedIn: true, admin: true })} />)
    expect(await screen.findByRole('heading', { name: 'Users' })).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/admin/users')
  })

  it('makes another user an admin, but never changes your own access', async () => {
    const updateUser = vi.fn()
    await router.navigate('/admin/users')
    render(<App transport={transport({ signedIn: true, admin: true, updateUser })} />)
    const other = await screen.findByRole('switch', { name: 'Admin access for Grace Hopper' })
    expect(other).not.toBeChecked()
    expect(screen.getByRole('switch', { name: 'Admin access for Ada Lovelace' })).toBeDisabled()

    fireEvent.click(other)
    await waitFor(() =>
      expect(updateUser).toHaveBeenCalledWith({ id: '2', admin: true, disabled: undefined }),
    )
  })

  it('says why backups are off, and only warns when they were scheduled', async () => {
    await router.navigate('/admin/database')
    render(<App transport={transport({ signedIn: true, admin: true })} />)
    expect(await screen.findByText('No bucket is set up')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Back up now' })).not.toBeInTheDocument()
    expect(screen.queryByText('Scheduled backups aren’t running')).not.toBeInTheDocument()

    cleanup()
    queryClient.clear()
    render(<App transport={transport({ signedIn: true, admin: true, backupHour: 4 })} />)
    expect(await screen.findByText('Scheduled backups aren’t running')).toBeInTheDocument()
  })

  it('opens sign-up with an invite while sign-up is closed', async () => {
    await router.navigate('/register?invite=good')
    render(<App transport={transport({ signupEnabled: false, inviteAdmin: true })} />)
    expect(
      await screen.findByRole('heading', { name: 'Create your Wisconsin AUV account' }),
    ).toBeInTheDocument()
    expect(screen.getByText('admin')).toBeInTheDocument()
  })

  it('turns away an invite that no longer works', async () => {
    await router.navigate('/register?invite=old')
    render(<App transport={transport()} />)
    expect(
      await screen.findByRole('heading', { name: 'This invite has expired' }),
    ).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Create account' })).not.toBeInTheDocument()
  })

  it('keeps unverified accounts on the verify page', async () => {
    await router.navigate('/admin/users')
    render(<App transport={transport({ signedIn: true, admin: true, emailVerified: false })} />)
    expect(await screen.findByRole('heading', { name: 'Verify your email' })).toBeInTheDocument()
    expect(screen.getByText('ada@wisc.edu')).toBeInTheDocument()
    expect(screen.queryByRole('heading', { name: 'Users' })).not.toBeInTheDocument()
  })

  it('signs in with an emailed code', async () => {
    render(<App transport={transport()} />)
    fireEvent.change(await screen.findByRole('textbox', { name: 'Username or email' }), {
      target: { value: 'ada' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Email sign-in code' }))
    const code = await screen.findByRole('textbox', { name: 'Code' })

    fireEvent.change(code, { target: { value: '000000' } })
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'That code is incorrect or has expired',
    )
    expect(code).toHaveValue('')
  })

  it('asks for the password after the username and shows a wrong password', async () => {
    render(<App transport={transport()} />)
    const login = await screen.findByRole('textbox', { name: 'Username or email' })
    expect(screen.queryByLabelText('Password')).not.toBeInTheDocument()

    fireEvent.change(login, { target: { value: 'ada' } })
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    const password = await screen.findByLabelText('Password')
    expect(login).toHaveAttribute('readonly')

    fireEvent.change(password, { target: { value: 'wrong' } })
    fireEvent.click(screen.getByRole('button', { name: 'Sign in' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Incorrect username or password')
    expect(password).toHaveAttribute('aria-invalid', 'true')

    fireEvent.change(password, { target: { value: 'wrong again' } })
    expect(password).not.toHaveAttribute('aria-invalid')
  })

  const waiting = '/authorize/continue?request=1'
  const toLogin = (extra = '') => `/login?next=${encodeURIComponent(waiting)}${extra}`

  async function signIn() {
    fireEvent.click(await screen.findByRole('button', { name: 'Continue' }))
    fireEvent.change(await screen.findByLabelText('Password'), { target: { value: 'right' } })
    fireEvent.click(screen.getByRole('button', { name: 'Sign in' }))
  }

  it('fills in the email from an app, then goes back to it', async () => {
    await router.navigate(toLogin('&login=ada%40wisc.edu'))
    render(<App transport={transport()} />)
    expect(await screen.findByRole('textbox', { name: 'Username or email' })).toHaveValue(
      'ada@wisc.edu',
    )
    await signIn()
    await waitFor(() => expect(leaveTo).toHaveBeenCalledWith(waiting))
  })

  it('asks someone signed in to sign in again when an app wants that', async () => {
    await router.navigate(toLogin('&login=ada&again=1'))
    render(<App transport={transport({ signedIn: true })} />)
    expect(await screen.findByText('Sign in again to continue')).toBeInTheDocument()
    expect(leaveTo).not.toHaveBeenCalled()
    await signIn()
    await waitFor(() => expect(leaveTo).toHaveBeenCalledWith(waiting))
  })

  it('keeps the app waiting while someone signs up instead', async () => {
    await router.navigate(toLogin())
    render(<App transport={transport()} />)
    fireEvent.click(await screen.findByRole('link', { name: 'Sign up' }))
    await screen.findByRole('heading', { name: 'Create your Wisconsin AUV account' })
    expect(new URLSearchParams(router.state.location.search).get('next')).toBe(waiting)
  })

  it('asks before signing out for an app', async () => {
    await router.navigate('/sign-out')
    render(<App transport={transport({ signedIn: true })} />)
    fireEvent.click(await screen.findByRole('button', { name: 'Sign out' }))
    expect(await screen.findByRole('heading', { name: 'Sign in' })).toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent('You’re signed out')
  })

  it.each([
    ['/error?reason=expired', 'Your sign-in timed out', 'Go to your account', '/account'],
    ['/error?reason=app', 'We couldn’t sign you in to that app', 'Go to your account', '/account'],
    ['/error?reason=sign-out', 'We couldn’t sign you out', 'Sign out here', '/sign-out'],
    ['/error', 'We couldn’t finish what the app asked for', 'Go to your account', '/account'],
  ])('explains %s and gives a way out', async (path, heading, link, to) => {
    await router.navigate(path)
    render(<App transport={transport({ signedIn: true })} />)
    expect(await screen.findByRole('heading', { name: heading })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: link })).toHaveAttribute('href', to)
  })
})
