import type { MessageInitShape } from '@bufbuild/protobuf'
import { timestampFromMs, timestampNow } from '@bufbuild/protobuf/wkt'
import { Code, ConnectError, createRouterTransport } from '@connectrpc/connect'
import { startAuthentication, startRegistration } from '@simplewebauthn/browser'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { useFlashStore } from '@wisconsin-auv/ui/flash'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AuditService } from '@/gen/wisconsinauv/auth/v1/audit_pb'
import { AuthService } from '@/gen/wisconsinauv/auth/v1/auth_pb'
import { PasskeyKind, PasskeySchema, PasskeyService } from '@/gen/wisconsinauv/auth/v1/passkey_pb'
import { SessionService } from '@/gen/wisconsinauv/auth/v1/session_pb'
import { UserService } from '@/gen/wisconsinauv/auth/v1/user_pb'
import { leaveTo } from '@/lib/leave'
import { detectPasskeys, unlockFor } from '@/lib/passkeys'
import { queryClient } from '@/lib/queryClient'
import { router } from '@/router'
import App from './App'

vi.mock('@/lib/leave', () => ({ leaveTo: vi.fn() }))
vi.mock('@simplewebauthn/browser', () => ({
  startAuthentication: vi.fn(),
  startRegistration: vi.fn(),
  browserSupportsWebAuthnAutofill: () => Promise.resolve(false),
  WebAuthnAbortService: { cancelCeremony: vi.fn() },
}))

const MAC = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Chrome/143.0.0.0 Safari/537.36'
const WINDOWS = 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/143.0.0.0 Safari/537.36'
const IPHONE = 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_7 like Mac OS X) Version/26.0 Safari/604.1'

const here = window.location.origin
const elsewhere = 'https://elsewhere.test'
const giddey = { id: 'giddey', name: 'Josh Giddey', username: 'giddey', email: 'giddey@wisc.edu' }
const icloud: MessageInitShape<typeof PasskeySchema> = {
  id: 'icloud',
  provider: 'iCloud Keychain',
  kind: PasskeyKind.BUILT_IN,
  synced: true,
  device: 'Chrome on macOS',
  createdAt: timestampFromMs(1000),
}
const bitwarden: MessageInitShape<typeof PasskeySchema> = {
  ...icloud,
  id: 'bitwarden',
  provider: 'Bitwarden',
  kind: PasskeyKind.PASSWORD_MANAGER,
}

function browser({ userAgent = MAC, unlock = true, manager = false } = {}) {
  vi.stubGlobal(
    'PublicKeyCredential',
    Object.assign(function PublicKeyCredential() {}, {
      isUserVerifyingPlatformAuthenticatorAvailable: () => Promise.resolve(unlock),
    }),
  )
  // Any of the browser's own functions will do.
  const credentials = Object.create({ create: Math.max })
  if (manager) credentials.create = () => {}
  vi.stubGlobal('navigator', {
    userAgent,
    maxTouchPoints: 0,
    language: 'en-US',
    credentials,
  })
}

function setup({
  site = 'auth',
  signedIn = true,
  signedInAt = timestampNow(),
  admin = false,
  passkeys = [] as (typeof icloud)[],
  added = icloud,
  finishError = undefined as ConnectError | undefined,
} = {}) {
  const calls = { remove: vi.fn(), adminRemove: vi.fn() }
  const user = () => ({
    ...giddey,
    admin,
    emailVerified: true,
    hasPassword: true,
    hasPasskey: passkeys.length > 0,
  })
  const transport = createRouterTransport(({ service }) => {
    service(AuthService, {
      getSession: () => ({
        user: signedIn ? user() : undefined,
        signedInAt: signedIn ? signedInAt : undefined,
        authUrl: site === 'auth' ? here : elsewhere,
        idUrl: site === 'id' ? here : elsewhere,
      }),
      login: () => {
        signedIn = true
        return {}
      },
    })
    service(PasskeyService, {
      startPasskeySignIn: () => ({ requestId: 'in', options: '{"rpId":"localhost"}' }),
      finishPasskeySignIn: () => {
        if (finishError) throw finishError
        signedIn = true
        passkeys = [added]
        return { passkey: added }
      },
      startPasskeySetup: () => ({ requestId: 'up', options: '{"authenticatorSelection":{}}' }),
      finishPasskeySetup: () => {
        passkeys = [added]
        return { passkey: added }
      },
      listMyPasskeys: () => ({ passkeys }),
      removeMyPasskey: ({ id }) => {
        calls.remove(id)
        passkeys = passkeys.filter((p) => p.id !== id)
        return {}
      },
    })
    service(SessionService, {
      listMySessions: () => ({ sessions: [] }),
      listSessions: () => ({ sessions: [] }),
    })
    service(AuditService, { listAuditLog: () => ({ entries: [] }) })
    service(UserService, {
      listUsers: () => ({ users: [user()] }),
      listUserPasskeys: () => ({ passkeys }),
      removeUserPasskey: ({ userId, passkeyId }) => {
        calls.adminRemove(userId, passkeyId)
        passkeys = passkeys.filter((p) => p.id !== passkeyId)
        return {}
      },
    })
  })
  return { ...calls, transport }
}

const credential = { id: 'cred', authenticatorAttachment: 'platform' }

beforeEach(() => {
  vi.mocked(startAuthentication).mockResolvedValue(credential as never)
  vi.mocked(startRegistration).mockResolvedValue(credential as never)
})

afterEach(async () => {
  cleanup()
  vi.unstubAllGlobals()
  vi.clearAllMocks()
  queryClient.clear()
  useFlashStore.setState({ flashes: [] })
  localStorage.clear()
  document.cookie = 'auth_passkey_offered=; path=/; max-age=0'
  await router.navigate('/')
})

describe('detecting passkeys', () => {
  it.each([
    ['a Mac', { userAgent: MAC, maxTouchPoints: 0 }, 'touch-id'],
    ['an iPad', { userAgent: MAC, maxTouchPoints: 5 }, 'face-id'],
    ['an iPhone', { userAgent: IPHONE, maxTouchPoints: 5 }, 'face-id'],
    ['Windows', { userAgent: WINDOWS, maxTouchPoints: 0 }, 'windows-hello'],
    ['Linux', { userAgent: 'X11; Linux x86_64', maxTouchPoints: 0 }, null],
  ])('knows how %s unlocks', (_, device, unlock) => {
    expect(unlockFor(device)).toBe(unlock)
  })

  it('tells a password manager from the browser', async () => {
    browser()
    expect(await detectPasskeys()).toEqual({ manager: false, unlock: 'touch-id' })
    browser({ manager: true })
    expect((await detectPasskeys()).manager).toBe(true)
  })
})

describe('adding a passkey', () => {
  it.each([
    [{}, 'Set up Touch ID', 'platform'],
    [{ userAgent: WINDOWS }, 'Set up Windows Hello', 'platform'],
    // The manager leaves the browser to it if the site asks for this device.
    [{ manager: true }, 'Save a passkey', undefined],
    [{ unlock: false }, 'Use a phone or security key', 'cross-platform'],
  ])('fits the button and request to the device: %o', async (device, name, attachment) => {
    browser(device)
    await router.navigate('/passkey?add=1&next=/account')
    render(<App transport={setup().transport} />)
    fireEvent.click(await screen.findByRole('button', { name }))
    expect(await screen.findByRole('heading', { name: 'Passkey added' })).toBeInTheDocument()
    const { optionsJSON } = vi.mocked(startRegistration).mock.calls[0]![0]
    expect(optionsJSON.authenticatorSelection?.authenticatorAttachment).toBe(attachment)

    fireEvent.click(screen.getByRole('button', { name: 'Back to your account' }))
    await waitFor(() => expect(leaveTo).toHaveBeenCalledWith(`${elsewhere}/account`))
  })

  it('is offered once after signing in', async () => {
    browser()
    await router.navigate('/login')
    const { transport } = setup()
    const { unmount } = render(<App transport={transport} />)
    fireEvent.click(await screen.findByRole('button', { name: 'Not now' }))
    await waitFor(() => expect(leaveTo).toHaveBeenCalledWith(`${elsewhere}/`))
    unmount()

    vi.mocked(leaveTo).mockClear()
    await router.navigate('/login')
    render(<App transport={transport} />)
    await waitFor(() => expect(leaveTo).toHaveBeenCalledWith(`${elsewhere}/`))
    expect(screen.queryByRole('button', { name: 'Not now' })).not.toBeInTheDocument()
  })

  it.each([
    ['nothing here can save one', { unlock: false }, []],
    ['the account has one', {}, [icloud]],
  ])('isn’t offered when %s', async (_, device, passkeys) => {
    browser(device)
    await router.navigate('/login')
    render(<App transport={setup({ passkeys }).transport} />)
    await waitFor(() => expect(leaveTo).toHaveBeenCalledWith(`${elsewhere}/`))
  })

  it('asks for a new sign-in when the last one is old', async () => {
    browser()
    await router.navigate('/passkey?add=1&next=/account')
    render(<App transport={setup({ signedInAt: timestampFromMs(1000) }).transport} />)
    await waitFor(() => expect(router.state.location.pathname).toBe('/login'))
    const params = new URLSearchParams(router.state.location.search)
    expect(params.get('again')).toBe('1')
    expect(params.get('next')).toBe('/passkey?add=1&next=/account')
  })

  it('can be cancelled even if the password manager doesn’t answer', async () => {
    browser({ manager: true })
    vi.mocked(startRegistration).mockReturnValueOnce(new Promise(() => {}))
    await router.navigate('/passkey')
    render(<App transport={setup().transport} />)
    fireEvent.click(await screen.findByRole('button', { name: 'Save a passkey' }))
    expect(
      await screen.findByRole('heading', { name: 'Check your password manager' }),
    ).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))

    fireEvent.click(await screen.findByRole('button', { name: 'Use a phone or security key' }))
    expect(await screen.findByRole('heading', { name: 'Passkey added' })).toBeInTheDocument()
    const { optionsJSON } = vi.mocked(startRegistration).mock.lastCall![0]
    expect(optionsJSON.authenticatorSelection?.authenticatorAttachment).toBe('cross-platform')
  })

  it('can be tried again after it’s cancelled', async () => {
    browser()
    vi.mocked(startRegistration).mockRejectedValueOnce(
      Object.assign(new Error('no'), { name: 'NotAllowedError' }),
    )
    await router.navigate('/passkey')
    render(<App transport={setup().transport} />)
    fireEvent.click(await screen.findByRole('button', { name: 'Set up Touch ID' }))
    expect(await screen.findByText(/It was cancelled, timed out/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Set up Touch ID' })).toBeEnabled()
  })
})

describe('signing in with a passkey', () => {
  it('names the one used here last time', async () => {
    browser()
    await router.navigate('/login')
    const first = render(<App transport={setup({ signedIn: false }).transport} />)
    fireEvent.click(await screen.findByRole('button', { name: /Sign in with a passkey/ }))
    await waitFor(() => expect(leaveTo).toHaveBeenCalledWith(`${elsewhere}/`))
    first.unmount()
    queryClient.clear()

    await router.navigate('/login?again=1')
    render(<App transport={setup({ signedIn: false }).transport} />)
    expect(await screen.findByRole('button', { name: /Sign in with Touch ID/ })).toBeInTheDocument()
  })

  it('says when the passkey was removed', async () => {
    browser()
    await router.navigate('/login')
    const finishError = new ConnectError('that passkey was removed', Code.NotFound)
    render(<App transport={setup({ signedIn: false, finishError }).transport} />)
    fireEvent.click(await screen.findByRole('button', { name: /Sign in with a passkey/ }))
    expect(await screen.findByText(/that passkey was removed/i)).toBeInTheDocument()
    expect(leaveTo).not.toHaveBeenCalled()
  })

  it('has no button where passkeys don’t work', async () => {
    await router.navigate('/login')
    render(<App transport={setup({ signedIn: false }).transport} />)
    await screen.findByRole('button', { name: 'Continue' })
    expect(screen.queryByRole('button', { name: /passkey/ })).not.toBeInTheDocument()
  })
})

describe('managing passkeys', () => {
  it('removes one from the account page', async () => {
    browser()
    await router.navigate('/account')
    const { transport, remove } = setup({ site: 'id', passkeys: [icloud, bitwarden] })
    render(<App transport={transport} />)
    const list = await screen.findByRole('list', { name: 'Passkeys' })
    expect(within(list).getByRole('link', { name: 'Add a passkey' })).toHaveAttribute(
      'href',
      `${elsewhere}/passkey?add=1&next=%2Faccount`,
    )
    fireEvent.click(within(list).getByRole('button', { name: 'Remove Bitwarden' }))
    const alert = await screen.findByRole('dialog')
    expect(within(alert).getByText(/Delete it from Bitwarden too/)).toBeInTheDocument()
    fireEvent.click(within(alert).getByRole('button', { name: 'Remove' }))
    await waitFor(() => expect(within(list).queryByText('Bitwarden')).not.toBeInTheDocument())
    expect(remove.mock.calls).toEqual([['bitwarden']])
    expect(within(list).getByText('iCloud Keychain')).toBeInTheDocument()
  })

  it('lets an admin remove someone’s', async () => {
    browser()
    await router.navigate('/admin/users/giddey')
    const { transport, adminRemove } = setup({ site: 'id', admin: true, passkeys: [bitwarden] })
    render(<App transport={transport} />)
    fireEvent.click(await screen.findByRole('button', { name: 'Remove Bitwarden' }))
    const alert = await screen.findByRole('dialog')
    fireEvent.click(within(alert).getByRole('button', { name: 'Remove' }))
    expect(await screen.findByText('No passkeys')).toBeInTheDocument()
    expect(adminRemove.mock.calls).toEqual([['giddey', 'bitwarden']])
  })
})
