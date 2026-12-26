import { create } from '@bufbuild/protobuf'
import { Code, ConnectError, createRouterTransport } from '@connectrpc/connect'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { useFlashStore } from '@wisconsin-auv/ui/flash'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AppService } from '@/gen/wisconsinauv/auth/v1/app_pb'
import {
  AuthService,
  ConfirmationRequiredSchema,
  UpdateProfileRequestSchema,
} from '@/gen/wisconsinauv/auth/v1/auth_pb'
import { SessionService } from '@/gen/wisconsinauv/auth/v1/session_pb'
import { useConfirm } from '@/lib/confirm'
import { queryClient } from '@/lib/queryClient'
import { interceptors } from '@/lib/transport'
import { router } from '@/router'
import App from './App'

vi.mock('@/lib/leave', () => ({ leaveTo: vi.fn() }))

const cooper = { id: '1', name: 'Cooper Flagg', username: 'cooper', email: 'cooper@wisc.edu' }
const krill = { id: 'krill', name: 'Krill' }

function setup({ hasPassword = true } = {}) {
  let confirmed = false
  const calls = { updateProfile: vi.fn(), createApp: vi.fn() }
  const sensitive = (call: () => void) => {
    call()
    if (confirmed) return
    throw new ConnectError("confirm it's you to continue", Code.FailedPrecondition, undefined, [
      { desc: ConfirmationRequiredSchema, value: {} },
    ])
  }
  const transport = createRouterTransport(
    ({ service }) => {
      service(AuthService, {
        getSession: () => ({
          user: { ...cooper, admin: true, emailVerified: true, hasPassword },
          authUrl: 'https://auth.test',
          idUrl: window.location.origin,
        }),
        updateProfile: (req) => {
          sensitive(() => calls.updateProfile(req.email))
          return {}
        },
        confirmPassword: (req) => {
          if (req.password !== 'right') {
            throw new ConnectError('incorrect password', Code.InvalidArgument)
          }
          confirmed = true
          return {}
        },
      })
      service(SessionService, { listMySessions: () => ({}) })
      service(AppService, {
        listApps: () => ({}),
        createApp: (req) => {
          sensitive(() => calls.createApp(req.settings?.name))
          return { app: krill, clientSecret: 'the-client-secret' }
        },
      })
    },
    { transport: { interceptors } },
  )
  render(<App transport={transport} />)
  return { transport, ...calls }
}

async function openProfile() {
  fireEvent.click(await screen.findByRole('button', { name: 'Edit profile' }))
}

async function changeEmail() {
  fireEvent.change(await screen.findByRole('textbox', { name: 'Email' }), {
    target: { value: 'flagg@wisc.edu' },
  })
  fireEvent.click(screen.getByRole('button', { name: 'Save' }))
  return screen.findByRole('dialog', { name: 'Confirm it’s you' })
}

function answer(dialog: HTMLElement, password: string) {
  fireEvent.change(within(dialog).getByLabelText('Password'), { target: { value: password } })
  fireEvent.click(within(dialog).getByRole('button', { name: 'Confirm' }))
}

const gone = (name: string) =>
  waitFor(() => expect(screen.queryByRole('dialog', { name })).not.toBeInTheDocument())

describe('confirming it’s you', () => {
  afterEach(async () => {
    useConfirm.getState().answer?.(false)
    cleanup()
    queryClient.clear()
    useFlashStore.setState({ flashes: [] })
    await router.navigate('/')
  })

  it('tries the change again after the right password, and keeps the password nowhere', async () => {
    await router.navigate('/account')
    const { updateProfile } = setup()
    await openProfile()
    const dialog = await changeEmail()
    expect(within(dialog).getByLabelText('Password')).toHaveFocus()

    answer(dialog, 'wrong')
    expect(await within(dialog).findByRole('alert')).toHaveTextContent('Incorrect password')
    expect(updateProfile).toHaveBeenCalledTimes(1)

    answer(dialog, 'right')
    await gone('Confirm it’s you')
    expect(await screen.findByText('Profile saved')).toBeInTheDocument()
    expect(updateProfile.mock.calls).toEqual([['flagg@wisc.edu'], ['flagg@wisc.edu']])
    await waitFor(() => {
      const kept = queryClient.getMutationCache().getAll()
      expect(JSON.stringify(kept.map((m) => m.state.variables))).not.toContain('right')
    })
  })

  it('shows no error after cancelling, and asks again next time', async () => {
    await router.navigate('/account')
    const { updateProfile } = setup()
    await openProfile()
    const dialog = await changeEmail()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    await gone('Confirm it’s you')
    await waitFor(() => expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled())
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(updateProfile).toHaveBeenCalledOnce()
    await changeEmail()
  })

  it('offers only signing in again to someone without a password', async () => {
    await router.navigate('/account?a=1')
    setup({ hasPassword: false })
    await openProfile()
    const dialog = await changeEmail()
    expect(within(dialog).queryByLabelText('Password')).not.toBeInTheDocument()
    expect(within(dialog).getByRole('link', { name: 'Sign in again' })).toHaveAttribute(
      'href',
      '/sign-in?again=1&next=%2Faccount%3Fa%3D1',
    )
  })

  it('opens over another dialog and leaves it alone', async () => {
    await router.navigate('/admin/apps')
    const { createApp } = setup()
    fireEvent.click(await screen.findByRole('button', { name: 'New app' }))
    fireEvent.change(await screen.findByRole('textbox', { name: 'Name' }), {
      target: { value: 'Krill' },
    })
    fireEvent.change(screen.getByRole('textbox', { name: 'Sign-in return addresses' }), {
      target: { value: 'https://krill.test/callback' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Create app' }))
    let dialog = await screen.findByRole('dialog', { name: 'Confirm it’s you' })
    expect(within(dialog).getByRole('link', { name: 'Sign in again instead' })).toBeInTheDocument()
    // Only the one on top can be used. The other is hidden from everything.
    expect(screen.getAllByRole('dialog')).toEqual([dialog])

    fireEvent.keyDown(dialog, { key: 'Escape' })
    await gone('Confirm it’s you')
    expect(await screen.findByRole('textbox', { name: 'Name' })).toHaveValue('Krill')
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Create app' }))
    dialog = await screen.findByRole('dialog', { name: 'Confirm it’s you' })
    answer(dialog, 'right')
    expect(await screen.findByRole('textbox', { name: 'Client secret' })).toHaveValue(
      'the-client-secret',
    )
    expect(createApp).toHaveBeenCalledTimes(3)
  })

  it('asks once for calls that fail together', async () => {
    await router.navigate('/account')
    const { transport, updateProfile } = setup()
    await screen.findByRole('button', { name: 'Edit profile' })
    const call = (email: string) =>
      transport.unary(
        AuthService.method.updateProfile,
        undefined,
        undefined,
        undefined,
        create(UpdateProfileRequestSchema, { email }),
      )
    const both = Promise.all([call('a@wisc.edu'), call('b@wisc.edu')])
    const dialog = await screen.findByRole('dialog', { name: 'Confirm it’s you' })
    expect(screen.getAllByRole('dialog')).toHaveLength(1)
    await waitFor(() => expect(updateProfile).toHaveBeenCalledTimes(2))
    answer(dialog, 'right')
    await both
    expect(updateProfile).toHaveBeenCalledTimes(4)
    await gone('Confirm it’s you')
  })
})
