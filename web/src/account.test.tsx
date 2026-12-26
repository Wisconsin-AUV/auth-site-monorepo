import { timestampFromMs } from '@bufbuild/protobuf/wkt'
import { Code, ConnectError, createRouterTransport } from '@connectrpc/connect'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { useFlashStore } from '@wisconsin-auv/ui/flash'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AuthService } from '@/gen/wisconsinauv/auth/v1/auth_pb'
import { FieldType } from '@/gen/wisconsinauv/auth/v1/attribute_pb'
import { PreferenceService } from '@/gen/wisconsinauv/auth/v1/preference_pb'
import { SessionService } from '@/gen/wisconsinauv/auth/v1/session_pb'
import { queryClient } from '@/lib/queryClient'
import { router } from '@/router'
import App from './App'

const giddey = { id: '2', name: 'Josh Giddey', username: 'giddey', email: 'giddey@wisc.edu' }
const apps = [
  { id: 'krill', name: 'Krill' },
  { id: 'sim', name: 'Sim' },
]
const strong = 'Lakeshore-Heron-77'

async function setup({
  hasPassword = true,
  pendingEmail = '',
  emailCodesEnabled = true,
  theme = '',
  preferencesFail = false,
} = {}) {
  const calls = {
    updateProfile: vi.fn(),
    changePassword: vi.fn(),
    revoke: vi.fn(),
    setPreference: vi.fn(),
  }
  const values: Record<string, string> = {}
  let sessions = [
    { id: 'phone', device: 'Safari on iOS', lastSeenAt: timestampFromMs(1000) },
    { id: 'here', device: 'Firefox on Linux', current: true },
  ]
  const transport = createRouterTransport(({ service }) => {
    service(AuthService, {
      getSession: () => ({
        user: { ...giddey, emailVerified: true, hasPassword, pendingEmail },
        emailCodesEnabled,
        theme,
        authUrl: 'https://auth.test',
        idUrl: window.location.origin,
      }),
      updateProfile: (req) => {
        calls.updateProfile(req.name, req.email)
        if (req.email === giddey.email) pendingEmail = ''
        else pendingEmail = req.email
        return { user: { ...giddey, pendingEmail } }
      },
      changePassword: (req) => {
        calls.changePassword(req.currentPassword, req.newPassword)
        sessions = sessions.filter((s) => s.current)
        return {}
      },
    })
    service(PreferenceService, {
      listMyPreferences: () => ({
        preferences: [
          { preference: { key: 'theme', label: 'Theme', type: FieldType.CHOICE } },
          {
            preference: {
              key: 'motion',
              label: 'Reduce motion',
              type: FieldType.BOOLEAN,
              defaultValue: 'true',
            },
            value: values.motion,
            apps,
          },
          {
            preference: {
              key: 'units',
              label: 'Units',
              type: FieldType.CHOICE,
              choices: [
                { value: 'metric', label: 'Metric' },
                { value: 'imperial', label: 'Imperial' },
              ],
              defaultValue: 'metric',
            },
            value: values.units,
            apps,
          },
          {
            preference: {
              key: 'zone',
              label: 'Time zone',
              type: FieldType.CHOICE,
              choices: ['Eastern', 'Central', 'Mountain', 'Pacific'].map((label) => ({
                value: label,
                label,
              })),
            },
            value: values.zone,
            apps,
          },
          {
            preference: {
              key: 'rows',
              label: 'Rows per page',
              type: FieldType.NUMBER,
              defaultValue: '25',
            },
            value: values.rows,
            apps,
          },
        ],
      }),
      setMyPreference: ({ key, value }) => {
        calls.setPreference(key, value)
        if (preferencesFail) throw new ConnectError('try again', Code.Internal)
        if (key === 'theme') theme = value === 'auto' ? '' : value
        else values[key] = value
        return {}
      },
    })
    service(SessionService, {
      listMySessions: () => ({ sessions }),
      revokeMySession: (req) => {
        calls.revoke(req.id)
        sessions = sessions.filter((s) => s.id !== req.id)
        return {}
      },
    })
  })
  await router.navigate('/account')
  render(<App transport={transport} />)
  await screen.findByText('Firefox on Linux')
  return calls
}

const type = (dialog: HTMLElement, label: string, value: string) =>
  fireEvent.change(within(dialog).getByLabelText(label), { target: { value } })

describe('account page', () => {
  afterEach(async () => {
    cleanup()
    queryClient.clear()
    useFlashStore.setState({ flashes: [] })
    await router.navigate('/')
  })

  it('lists this device first, and signs out only the others', async () => {
    const { revoke } = await setup()
    const devices = screen.getAllByText(/ on (iOS|Linux)$/).map((d) => d.textContent)
    expect(devices).toEqual(['Firefox on Linux', 'Safari on iOS'])
    expect(screen.queryByRole('button', { name: 'Sign out Firefox on Linux' })).toBeNull()

    fireEvent.click(screen.getByRole('button', { name: 'Sign out Safari on iOS' }))
    await waitFor(() => expect(screen.queryByText('Safari on iOS')).not.toBeInTheDocument())
    expect(revoke.mock.calls).toEqual([['phone']])
    // The button that had the focus is gone.
    await waitFor(() => expect(screen.getByRole('list', { name: 'Devices' })).toHaveFocus())
  })

  it('changes the password, reloads the devices, and keeps the password nowhere', async () => {
    const { changePassword } = await setup()
    fireEvent.click(screen.getByRole('button', { name: 'Change password' }))
    const dialog = await screen.findByRole('dialog', { name: 'Change password' })
    type(dialog, 'Current password', 'old one')
    type(dialog, 'New password', strong)
    type(dialog, 'Confirm new password', strong)
    const submit = within(dialog).getByRole('button', { name: 'Change password' })
    await waitFor(() => expect(submit).toBeEnabled(), { timeout: 5000 })
    fireEvent.click(submit)

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(changePassword.mock.calls).toEqual([['old one', strong]])
    expect(screen.queryByText('Safari on iOS')).not.toBeInTheDocument()
    await waitFor(() => {
      const kept = queryClient.getMutationCache().getAll()
      expect(JSON.stringify(kept.map((m) => m.state.variables))).not.toContain(strong)
    })
  })

  it('doesn’t ask for a current password when there is none', async () => {
    await setup({ hasPassword: false })
    fireEvent.click(screen.getByRole('button', { name: 'Set password' }))
    const dialog = await screen.findByRole('dialog', { name: 'Set a password' })
    expect(within(dialog).queryByLabelText('Current password')).not.toBeInTheDocument()
  })

  it('warns that saving the profile cancels a waiting email change', async () => {
    const { updateProfile } = await setup({ pendingEmail: 'josh@wisc.edu' })
    fireEvent.click(screen.getByRole('button', { name: 'Edit profile' }))
    const dialog = await screen.findByRole('dialog', { name: 'Edit profile' })
    expect(
      within(dialog).getByText('Saving cancels the change to josh@wisc.edu.'),
    ).toBeInTheDocument()
    type(dialog, 'Name', 'Joshua Giddey')
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }))
    await waitFor(() =>
      expect(updateProfile.mock.calls).toEqual([['Joshua Giddey', 'giddey@wisc.edu']]),
    )
  })

  it('says to check the new email, and hands the focus back after cancelling', async () => {
    const { updateProfile } = await setup()
    fireEvent.click(screen.getByRole('button', { name: 'Edit profile' }))
    const dialog = await screen.findByRole('dialog', { name: 'Edit profile' })
    await waitFor(() => expect(within(dialog).getByLabelText('Name')).toHaveFocus())
    type(dialog, 'Email', 'josh@wisc.edu')
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }))
    expect(await screen.findByText('Enter the code we sent to josh@wisc.edu.')).toBeInTheDocument()
    expect(screen.queryByText('Profile saved')).not.toBeInTheDocument()

    fireEvent.click(await screen.findByRole('button', { name: 'Cancel change' }))
    expect(await screen.findByText('Email change cancelled')).toBeInTheDocument()
    expect(screen.queryByLabelText('Verify your new email')).not.toBeInTheDocument()
    expect(updateProfile).toHaveBeenLastCalledWith('Josh Giddey', 'giddey@wisc.edu')
    expect(screen.getByRole('button', { name: 'Edit profile' })).toHaveFocus()
  })

  it('shows a theme as soon as it’s picked, and takes it back if it wasn’t saved', async () => {
    const { setPreference } = await setup({ theme: 'light' })
    const root = document.documentElement
    expect(root.dataset.theme).toBe('light')
    expect(screen.getByRole('radio', { name: 'Light' })).toBeChecked()
    fireEvent.click(screen.getByRole('radio', { name: 'Dark' }))
    expect(root.dataset.theme).toBe('dark')
    await waitFor(() => expect(setPreference).toHaveBeenCalledWith('theme', 'dark'))
    await waitFor(() => expect(screen.getByRole('radio', { name: 'Dark' })).toBeChecked())
    fireEvent.click(screen.getByRole('radio', { name: 'System preference' }))
    await waitFor(() =>
      expect(screen.getByRole('radio', { name: 'System preference' })).toBeChecked(),
    )
    expect(root.dataset.theme).toBeUndefined()

    cleanup()
    queryClient.clear()
    await setup({ theme: 'light', preferencesFail: true })
    fireEvent.click(screen.getByRole('radio', { name: 'Dark' }))
    expect(await screen.findByText('Could not save the theme')).toBeInTheDocument()
    expect(root.dataset.theme).toBe('light')
    expect(screen.getByRole('radio', { name: 'Light' })).toBeChecked()
  })

  it('stays on the last theme when someone picks a few quickly', async () => {
    const { setPreference } = await setup()
    const root = document.documentElement
    expect(screen.getByText('Same as your device, light right now.')).toBeInTheDocument()
    const shown: (string | undefined)[] = []
    const observer = new MutationObserver(() => shown.push(root.dataset.theme))
    fireEvent.click(screen.getByRole('radio', { name: 'Dark' }))
    fireEvent.click(screen.getByRole('radio', { name: 'Light' }))
    observer.observe(root, { attributes: true, attributeFilter: ['data-theme'] })
    expect(await screen.findByText('Saved')).toBeInTheDocument()
    observer.disconnect()
    expect(setPreference.mock.calls).toEqual([
      ['theme', 'dark'],
      ['theme', 'light'],
    ])
    expect(shown).not.toContain('dark')
    expect(root.dataset.theme).toBe('light')
    expect(screen.getByText('Always light.')).toBeInTheDocument()
  })

  it('saves the preferences that apps share', async () => {
    const { setPreference } = await setup()
    expect(await screen.findAllByText('Used by Krill and Sim')).toHaveLength(4)
    expect(screen.queryByText('Saved')).toBeNull()
    const motion = screen.getByRole('switch', { name: 'Reduce motion' })
    expect(motion).toBeChecked()
    fireEvent.click(motion)
    expect(await screen.findByText('Saved')).toBeInTheDocument()
    expect(motion).not.toBeChecked()
    expect(setPreference).toHaveBeenLastCalledWith('motion', 'false')

    expect(screen.getByRole('radio', { name: 'Metric' })).toBeChecked()
    fireEvent.click(screen.getByRole('radio', { name: 'Imperial' }))
    await waitFor(() => expect(setPreference).toHaveBeenLastCalledWith('units', 'imperial'))
    expect(screen.getByRole('radio', { name: 'Imperial' })).toBeChecked()

    expect(screen.queryByRole('radio', { name: 'Central' })).toBeNull()
    expect(screen.getByRole('button', { name: 'Time zone' })).toHaveTextContent('Not set')
  })

  it('saves a typed preference on Enter or when someone leaves it', async () => {
    const { setPreference } = await setup()
    const rows = await screen.findByRole('spinbutton', { name: 'Rows per page' })
    fireEvent.change(rows, { target: { value: '10' } })
    fireEvent.keyDown(rows, { key: 'Escape' })
    expect(rows).toHaveValue(25)
    fireEvent.blur(rows)
    expect(setPreference).not.toHaveBeenCalled()

    fireEvent.change(rows, { target: { value: '50' } })
    fireEvent.keyDown(rows, { key: 'Enter' })
    expect(await screen.findByText('Saved')).toBeInTheDocument()
    fireEvent.blur(rows)
    expect(setPreference.mock.calls).toEqual([['rows', '50']])

    fireEvent.change(rows, { target: { value: '' } })
    fireEvent.blur(rows)
    expect(rows).toHaveValue(25)
    await waitFor(() => expect(setPreference).toHaveBeenLastCalledWith('rows', ''))
  })

  it('keeps what someone typed when it wasn’t saved', async () => {
    await setup({ preferencesFail: true })
    const rows = await screen.findByRole('spinbutton', { name: 'Rows per page' })
    fireEvent.change(rows, { target: { value: '50' } })
    fireEvent.blur(rows)
    expect(await screen.findByText('Could not save Rows per page')).toBeInTheDocument()
    expect(rows).toHaveValue(50)
    expect(rows).toBeInvalid()
    fireEvent.keyDown(rows, { key: 'Escape' })
    expect(rows).toHaveValue(25)
    expect(rows).toBeValid()
  })

  it('offers emailed codes only when the server can send them', async () => {
    await setup({ emailCodesEnabled: false })
    expect(screen.queryByText('Emailed code')).not.toBeInTheDocument()
  })
})
