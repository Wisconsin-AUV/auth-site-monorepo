import { timestampFromMs } from '@bufbuild/protobuf/wkt'
import { Code, ConnectError, createRouterTransport } from '@connectrpc/connect'
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AppService } from '@/gen/wisconsinauv/auth/v1/app_pb'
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

const cooper = { id: '1', name: 'Cooper Flagg', username: 'cooper', email: 'cooper@wisc.edu' }
const giddey = { id: '2', name: 'Josh Giddey', username: 'giddey', email: 'giddey@wisc.edu' }

const here = window.location.origin
const elsewhere = 'https://elsewhere.test'

function transport({
  site = 'id',
  signedIn = false,
  admin = false,
  emailVerified = true,
  signupEnabled = true,
  backupHour = -1,
  listUsers = vi.fn(),
}: {
  site?: 'auth' | 'id'
  signedIn?: boolean
  admin?: boolean
  emailVerified?: boolean
  signupEnabled?: boolean
  backupHour?: number
  listUsers?: () => void
} = {}) {
  let signedInAt = timestampFromMs(1000)
  return createRouterTransport(({ service }) => {
    service(AuthService, {
      getSession: () => ({
        user: signedIn ? { ...cooper, admin, emailVerified } : undefined,
        signedInAt: signedIn ? signedInAt : undefined,
        signupEnabled,
        emailVerificationRequired: true,
        emailCodesEnabled: true,
        teamName: 'Wisconsin AUV',
        signupEmailDomain: 'wisc.edu',
        authUrl: site === 'auth' ? here : elsewhere,
        idUrl: site === 'id' ? here : elsewhere,
      }),
      getWaitingApp: (req) => {
        if (req.requestId !== '1') throw new ConnectError('not found', Code.NotFound)
        return { app: { id: 'krill', name: 'Krill' } }
      },
      sendVerificationCode: () => ({}),
      requestSignInCode: () => ({}),
      requestPasswordReset: () => ({}),
      register: (req) => {
        if (req.username === 'cooper') {
          throw new ConnectError('that username is taken. Try another', Code.AlreadyExists)
        }
        throw new ConnectError('too many sign-ups from your network', Code.ResourceExhausted)
      },
      signInWithCode: (req) => {
        if (req.code !== '12345678') {
          throw new ConnectError(
            'that code is wrong or has expired. Send a new code',
            Code.InvalidArgument,
          )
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
    service(AppService, {
      listMyApps: () => ({
        apps: [
          {
            app: { id: 'krill', name: 'Krill', url: 'https://krill.test/' },
            roles: [{ key: 'labeler', label: 'Labeler' }],
          },
          { app: { id: 'sim', name: 'Sim' } },
        ],
      }),
    })
    service(SessionService, { listMySessions: () => ({ sessions: [] }) })
    service(UserService, {
      listUsers: () => {
        listUsers()
        return { users: [{ ...cooper, admin: true }, giddey] }
      },
    })
    service(InviteService, {
      checkInvite: (req) => {
        if (req.token === 'broken') throw new ConnectError('oops', Code.Internal)
        return { valid: req.token === 'good' }
      },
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

  it.each([
    ['/', '/sign-in'],
    ['/admin/invites?tab=emails', '/sign-in?next=%2Fadmin%2Finvites%3Ftab%3Demails'],
  ])('sends signed-out people at %s to sign in', async (path, to) => {
    await router.navigate(path)
    render(<App transport={transport()} />)
    await waitFor(() => expect(leaveTo).toHaveBeenCalledWith(to))
    expect(leaveTo).toHaveBeenCalledOnce()
  })

  it('sends an account with an unverified email to sign in, which verifies it', async () => {
    await router.navigate('/admin/users')
    render(<App transport={transport({ signedIn: true, admin: true, emailVerified: false })} />)
    await waitFor(() => expect(leaveTo).toHaveBeenCalledWith('/sign-in?next=%2Fadmin%2Fusers'))
    expect(screen.queryByRole('heading', { name: 'Users' })).not.toBeInTheDocument()
  })

  it.each([
    ['auth', '/'],
    ['auth', '/account'],
    ['auth', '/admin/invites?tab=emails'],
    ['id', '/login?next=%2Fauthorize%2Fcontinue%3Frequest%3D1'],
    ['id', '/register?invite=good'],
    ['id', '/signed-out'],
    ['id', '/verify'],
    ['id', '/no-access'],
  ] as const)('on %s, moves %s to the other site', async (site, path) => {
    await router.navigate(path)
    render(<App transport={transport({ site, signedIn: true })} />)
    await waitFor(() => expect(leaveTo).toHaveBeenCalledWith(elsewhere + path))
    expect(leaveTo).toHaveBeenCalledOnce()
    expect(screen.queryByRole('heading')).not.toBeInTheDocument()
  })

  it.each([
    ['/login', '/'],
    ['/login?next=%2Fadmin%2Fusers', '/admin/users'],
    ['/login?next=%2F%2Fevil.example', '/'],
  ])('sends someone signed in at %s on to id', async (path, to) => {
    await router.navigate(path)
    render(<App transport={transport({ site: 'auth', signedIn: true })} />)
    await waitFor(() => expect(leaveTo).toHaveBeenCalledWith(elsewhere + to))
  })

  it('shows the apps someone can use, without admin links for a non-admin', async () => {
    render(<App transport={transport({ signedIn: true })} />)
    const krill = await screen.findByRole('link', { name: /Krill/ })
    expect(krill).toHaveAttribute('href', 'https://krill.test/')
    expect(krill).toHaveTextContent('Labeler')
    expect(screen.getByText('Sim')).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Sim' })).not.toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Admin' })).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Account menu' }))
    expect(await screen.findByRole('menuitem', { name: 'Account' })).toBeInTheDocument()
    expect(screen.queryByRole('menuitem', { name: 'Admin' })).not.toBeInTheDocument()
  })

  it('signs out of id and lands on the auth site', async () => {
    render(<App transport={transport({ signedIn: true })} />)
    fireEvent.click(await screen.findByRole('button', { name: 'Account menu' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Sign out' }))
    await waitFor(() => expect(leaveTo).toHaveBeenCalledWith(`${elsewhere}/signed-out`))
    expect(leaveTo).toHaveBeenCalledOnce()
  })

  it('says someone is signed out', async () => {
    await router.navigate('/signed-out')
    render(<App transport={transport({ site: 'auth' })} />)
    expect(await screen.findByRole('heading', { name: 'Sign in' })).toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent('You’re signed out')
  })

  it.each(['/admin', '/admin/users', '/admin/settings'])(
    'keeps a non-admin out of %s',
    async (path) => {
      const listUsers = vi.fn()
      await router.navigate(path)
      render(<App transport={transport({ signedIn: true, listUsers })} />)
      expect(await screen.findByRole('heading', { name: 'Your apps' })).toBeInTheDocument()
      expect(router.state.location.pathname).toBe('/')
      expect(listUsers).not.toHaveBeenCalled()
    },
  )

  it('opens the admin panel on users for an admin', async () => {
    await router.navigate('/admin')
    render(<App transport={transport({ signedIn: true, admin: true })} />)
    expect(await screen.findByRole('heading', { name: 'Users' })).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/admin/users')
    expect(await screen.findByRole('link', { name: /Cooper Flagg.*Admin/ })).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: /Josh Giddey.*Admin/ })).not.toBeInTheDocument()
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
    render(<App transport={transport({ site: 'auth', signupEnabled: false })} />)
    expect(
      await screen.findByRole('heading', { name: 'Create your Wisconsin AUV account' }),
    ).toBeInTheDocument()
  })

  it('turns away an invite that no longer works', async () => {
    await router.navigate('/register?invite=old')
    render(<App transport={transport({ site: 'auth' })} />)
    expect(
      await screen.findByRole('heading', { name: 'This invite doesn’t work anymore' }),
    ).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Create account' })).not.toBeInTheDocument()
  })

  it('keeps unverified accounts on the verify page', async () => {
    await router.navigate('/verify')
    render(<App transport={transport({ site: 'auth', signedIn: true, emailVerified: false })} />)
    expect(await screen.findByRole('heading', { name: 'Verify your email' })).toBeInTheDocument()
    expect(screen.getByText('cooper@wisc.edu')).toBeInTheDocument()
  })

  it('signs in with an emailed code', async () => {
    await router.navigate('/login')
    render(<App transport={transport({ site: 'auth' })} />)
    fireEvent.change(await screen.findByRole('textbox', { name: 'Username or email' }), {
      target: { value: 'cooper' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Email sign-in code' }))
    const code = await screen.findByRole('textbox', { name: 'Code' })

    fireEvent.change(code, { target: { value: 'oil4-xq' } })
    expect(code).toHaveValue('0114XQ')
    fireEvent.change(code, { target: { value: '00000000' } })
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'We couldn’t sign you inThat code is wrong or has expired. Send a new code.',
    )
    expect(code).toHaveValue('')
  })

  async function typeLogin() {
    fireEvent.change(await screen.findByRole('textbox', { name: 'Username or email' }), {
      target: { value: 'cooper' },
    })
  }

  it('goes back a step with the browser’s Back button', async () => {
    await router.navigate('/login')
    render(<App transport={transport({ site: 'auth' })} />)
    await typeLogin()
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    await screen.findByLabelText('Password')
    // Asking for a code doesn't need the password.
    fireEvent.click(screen.getByRole('button', { name: 'Email sign-in code' }))
    await screen.findByRole('heading', { name: 'Check your email' })

    await act(() => router.navigate(-1))
    expect(await screen.findByLabelText('Password')).toHaveFocus()
    await act(() => router.navigate(-1))
    expect(await screen.findByRole('button', { name: 'Continue' })).toBeInTheDocument()
    expect(screen.getByRole('textbox', { name: 'Username or email' })).toHaveValue('cooper')
    expect(router.state.location.pathname).toBe('/login')
  })

  it('emails a code without the password step, and can switch to it', async () => {
    await router.navigate('/login')
    render(<App transport={transport({ site: 'auth' })} />)
    await typeLogin()
    fireEvent.click(screen.getByRole('button', { name: 'Email sign-in code' }))
    expect(await screen.findByRole('textbox', { name: 'Code' })).toHaveFocus()
    expect(screen.getByText('cooper')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /^Send a new code in \d+s$/ })).toBeDisabled()

    fireEvent.click(screen.getByRole('button', { name: 'Use password' }))
    await screen.findByLabelText('Password')
    fireEvent.click(screen.getByRole('button', { name: 'Change' }))
    expect(await screen.findByRole('button', { name: 'Continue' })).toBeInTheDocument()
  })

  it('starts over when it loads on a later step', async () => {
    await router.navigate('/login', { state: { step: 'password' } })
    render(<App transport={transport({ site: 'auth' })} />)
    await typeLogin()
    expect(screen.getByRole('button', { name: 'Continue' })).toBeInTheDocument()
    expect(screen.queryByLabelText('Password')).not.toBeInTheDocument()
  })

  it('asks for a reset code and goes back to change the account', async () => {
    await router.navigate('/reset-password')
    render(<App transport={transport({ site: 'auth' })} />)
    expect(await screen.findByRole('textbox', { name: 'Username or email' })).toHaveFocus()
    await typeLogin()
    fireEvent.click(screen.getByRole('button', { name: 'Send code' }))
    expect(await screen.findByRole('textbox', { name: 'Code' })).toHaveFocus()
    expect(screen.getByRole('link', { name: 'Back to sign in' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Change account' }))
    expect(await screen.findByRole('button', { name: 'Send code' })).toBeInTheDocument()
  })

  it('shows sign-up problems on their fields', async () => {
    await router.navigate('/register')
    render(<App transport={transport({ site: 'auth' })} />)
    const field = (name: string) => screen.getByRole('textbox', { name })
    await waitFor(() => expect(field('Name')).toHaveFocus())
    expect(screen.getByText('Use your @wisc.edu email')).toBeInTheDocument()
    const password = screen.getByLabelText('Password')
    fireEvent.change(field('Name'), { target: { value: 'Cooper' } })
    fireEvent.change(field('Username'), { target: { value: 'cooper' } })
    fireEvent.change(field('Email'), { target: { value: 'cooper@wisc.edu' } })
    fireEvent.change(password, { target: { value: 'weak' } })
    const submit = screen.getByRole('button', { name: 'Create account' })
    fireEvent.click(submit)
    expect(password).toHaveFocus()
    expect(screen.getByText('Hard to guess')).toBeInTheDocument()

    fireEvent.change(password, { target: { value: 'Vq7!mzRt-lagoon-42x' } })
    await waitFor(() => expect(password).not.toHaveAttribute('aria-invalid'))
    fireEvent.click(submit)
    expect(await screen.findByText('That username is taken. Try another.')).toBeInTheDocument()
    expect(field('Username')).toHaveFocus()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()

    fireEvent.change(field('Username'), { target: { value: 'cooper2' } })
    expect(screen.queryByText(/That username is taken/)).not.toBeInTheDocument()
    fireEvent.click(submit)
    expect(await screen.findByRole('alert')).toHaveTextContent('Too many sign-ups')
  })

  it('doesn’t call an invite expired when it couldn’t check', async () => {
    await router.navigate('/register?invite=broken')
    render(<App transport={transport({ site: 'auth' })} />)
    expect(
      await screen.findByRole(
        'heading',
        { name: 'We couldn’t check your invite' },
        { timeout: 4000 },
      ),
    ).toBeInTheDocument()
    expect(
      screen.getByText(/^Your invite may still be good\. There was a problem on our end/),
    ).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument()
  })

  it('asks for the password after the username and shows a wrong password', async () => {
    await router.navigate('/login')
    render(<App transport={transport({ site: 'auth' })} />)
    const login = await screen.findByRole('textbox', { name: 'Username or email' })
    expect(screen.queryByLabelText('Password')).not.toBeInTheDocument()

    fireEvent.change(login, { target: { value: 'cooper' } })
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
    await router.navigate(toLogin('&login=cooper%40wisc.edu'))
    render(<App transport={transport({ site: 'auth' })} />)
    expect(await screen.findByRole('textbox', { name: 'Username or email' })).toHaveValue(
      'cooper@wisc.edu',
    )
    await signIn()
    await waitFor(() => expect(leaveTo).toHaveBeenCalledWith(waiting))
  })

  it('asks someone signed in to sign in again when an app wants that', async () => {
    await router.navigate(toLogin('&login=cooper&again=1'))
    render(<App transport={transport({ site: 'auth', signedIn: true })} />)
    expect(await screen.findByText('Sign in again to continue')).toBeInTheDocument()
    expect(leaveTo).not.toHaveBeenCalled()
    await signIn()
    await waitFor(() => expect(leaveTo).toHaveBeenCalledWith(waiting))
  })

  it('keeps the app waiting while someone signs up instead', async () => {
    await router.navigate(toLogin())
    render(<App transport={transport({ site: 'auth' })} />)
    fireEvent.click(await screen.findByRole('link', { name: 'Sign up' }))
    await screen.findByRole('heading', { name: 'Create your Wisconsin AUV account' })
    expect(new URLSearchParams(router.state.location.search).get('next')).toBe(waiting)
  })

  it('asks before signing out for an app', async () => {
    await router.navigate('/sign-out')
    render(<App transport={transport({ site: 'auth', signedIn: true })} />)
    fireEvent.click(await screen.findByRole('button', { name: 'Sign out' }))
    expect(await screen.findByRole('heading', { name: 'Sign in' })).toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent('You’re signed out')
  })

  it('says which app and account have no access, and offers another account', async () => {
    await router.navigate(`/no-access?next=${encodeURIComponent(waiting)}`)
    render(<App transport={transport({ site: 'auth', signedIn: true })} />)
    expect(
      await screen.findByRole('heading', { name: 'You don’t have access to Krill' }),
    ).toBeInTheDocument()
    expect(screen.getByText('cooper@wisc.edu')).toBeInTheDocument()
    expect(screen.getByText(/ask an admin of Wisconsin AUV/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'See your apps' })).toHaveAttribute(
      'href',
      `${elsewhere}/`,
    )

    fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(leaveTo).toHaveBeenCalledWith(waiting)

    fireEvent.click(screen.getByRole('link', { name: 'Use another account' }))
    expect(await screen.findByRole('heading', { name: 'Sign in to Krill' })).toBeInTheDocument()
    expect(router.state.location.search).toBe(`?next=${encodeURIComponent(waiting)}&again=1`)
  })

  it.each([
    ['/authorize/continue?request=2', true],
    ['https://evil.example/authorize/continue?request=1', false],
  ])('doesn’t name an app for %s', async (next, canRetry) => {
    await router.navigate(`/no-access?next=${encodeURIComponent(next)}`)
    render(<App transport={transport({ site: 'auth', signedIn: true })} />)
    expect(
      await screen.findByRole('heading', { name: 'You don’t have access to this app' }),
    ).toBeInTheDocument()
    expect(screen.queryAllByRole('button', { name: 'Try again' })).toHaveLength(canRetry ? 1 : 0)
  })

  const id = elsewhere
  it.each([
    [
      'auth',
      '/error?reason=expired',
      'Your sign-in timed out',
      'Go to your account',
      id + '/account',
    ],
    [
      'auth',
      '/error?reason=app',
      'We couldn’t sign you in to that app',
      'Go to your account',
      id + '/account',
    ],
    [
      'auth',
      '/error?reason=sign-out',
      'We couldn’t sign you out',
      'Sign out here',
      here + '/sign-out',
    ],
    [
      'auth',
      '/error',
      'We couldn’t finish what the app asked for',
      'Go to your account',
      id + '/account',
    ],
    [
      'id',
      '/error',
      'We couldn’t finish what the app asked for',
      'Go to your account',
      here + '/account',
    ],
    ['id', '/error?reason=sign-in', 'We couldn’t sign you in', 'Try again', here + '/sign-in'],
  ] as const)('on %s, explains %s and gives a way out', async (site, path, heading, link, to) => {
    await router.navigate(path)
    render(<App transport={transport({ site, signedIn: true })} />)
    expect(await screen.findByRole('heading', { name: heading })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: link })).toHaveAttribute('href', to)
  })
})
