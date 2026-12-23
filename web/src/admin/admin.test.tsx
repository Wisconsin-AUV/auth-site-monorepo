import { Code, ConnectError, createRouterTransport } from '@connectrpc/connect'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, onTestFinished, vi } from 'vitest'
import App from '@/App'
import { AccessService, AccessSource } from '@/gen/wisconsinauv/auth/v1/access_pb'
import { AppService } from '@/gen/wisconsinauv/auth/v1/app_pb'
import { AttributeService, FieldType } from '@/gen/wisconsinauv/auth/v1/attribute_pb'
import { AuditService } from '@/gen/wisconsinauv/auth/v1/audit_pb'
import { AuthService } from '@/gen/wisconsinauv/auth/v1/auth_pb'
import { GroupService } from '@/gen/wisconsinauv/auth/v1/group_pb'
import { InviteService } from '@/gen/wisconsinauv/auth/v1/invite_pb'
import { SessionService } from '@/gen/wisconsinauv/auth/v1/session_pb'
import { SigningKeyService, SigningKeyState } from '@/gen/wisconsinauv/auth/v1/signing_key_pb'
import { UserService } from '@/gen/wisconsinauv/auth/v1/user_pb'
import { queryClient } from '@/lib/queryClient'
import { router } from '@/router'
import { toValues } from './attributes'

vi.mock('@/lib/leave', () => ({ leaveTo: vi.fn() }))

const cooper = { id: 'cooper', name: 'Cooper Flagg', username: 'cooper', email: 'cooper@wisc.edu' }
const giddey = { id: 'giddey', name: 'Josh Giddey', username: 'giddey', email: 'giddey@wisc.edu' }
const krill = { id: 'krill', name: 'Krill' }
const leads = { id: 'leads', name: 'Leads' }
const software = { id: 'software', name: 'Software' }

const labeler = { key: 'labeler', label: 'Labeler' }
const admin = { key: 'admin', label: 'Admin', permissions: ['Change settings'] }
const viewer = { key: 'viewer', label: 'Viewer', removed: true }

// Cooper is last, so the list of groups has no room for his picture.
const leadMembers = [
  { user: giddey, email: giddey.email },
  ...['Bam Adebayo', 'Coby White', 'Trae Young'].map((name) => ({
    user: { id: name, name },
    disabled: name === 'Trae Young',
  })),
  { user: cooper, email: cooper.email },
]

const gradYear = {
  id: 'grad',
  key: 'graduation_year',
  label: 'Graduation year',
  type: FieldType.NUMBER,
  userCount: 1,
}
const subteam = {
  id: 'subteam',
  key: 'subteam',
  label: 'Subteam',
  type: FieldType.CHOICE,
  choices: ['Hull', 'Software'],
}

const SECRET = 'the-client-secret'

function setup({
  graceAccess = {
    allowed: true,
    roles: [admin],
    source: AccessSource.GROUPS,
    groups: [{ group: leads, roleKey: 'admin' }],
  },
  grantRole = admin,
  ownAdminError = false,
}: {
  graceAccess?: object
  grantRole?: { key: string; label: string; permissions?: string[]; removed?: boolean }
  ownAdminError?: boolean
} = {}) {
  const calls = {
    setUserAccess: vi.fn(),
    setGroupAccess: vi.fn(),
    createInvite: vi.fn(),
    sendInvite: vi.fn(),
    addApprovedEmails: vi.fn(),
    setAppRoles: vi.fn(),
    replaceSigningKeys: vi.fn(),
    getGroup: vi.fn(),
    deleteGroup: vi.fn(),
    createAttribute: vi.fn(),
    setUserAttributes: vi.fn(),
  }
  const app = { ...krill, url: 'https://krill.test/' }
  const transport = createRouterTransport(({ service }) => {
    service(AuthService, {
      getSession: () => ({
        user: { ...cooper, admin: true, emailVerified: true },
        authUrl: 'https://auth.test',
        idUrl: window.location.origin,
        emailCodesEnabled: true,
      }),
    })
    service(UserService, {
      listUsers: () => ({
        users: [
          { ...cooper, admin: true },
          { ...giddey, attributes: [{ attributeId: 'grad', value: '2027' }] },
        ],
      }),
    })
    service(AttributeService, {
      listAttributes: () => ({ attributes: [gradYear, subteam] }),
      createAttribute: ({ key, type, choices, shared }) => {
        calls.createAttribute({ key, type, choices, shared })
        return {}
      },
      setUserAttributes: ({ userId, values }) => {
        calls.setUserAttributes(userId, toValues(values))
        return {}
      },
    })
    service(SessionService, { listSessions: () => ({}) })
    service(SigningKeyService, {
      listSigningKeys: () => ({ keys: [{ id: 'key-1', state: SigningKeyState.CURRENT }] }),
      replaceSigningKeys: () => {
        calls.replaceSigningKeys()
        return {}
      },
    })
    service(AuditService, {
      listAuditLog: () => ({
        entries: [
          { id: 1n, action: 'user.admin', actor: cooper, targetType: 'user', targetUser: giddey },
          // Neither of these accounts exists anymore.
          { id: 2n, action: 'user.delete', actorName: 'Ace Bailey', targetName: 'Coby White' },
        ],
      }),
      listAuditFilters: () => ({ actions: ['user.admin', 'user.delete'], actors: [cooper] }),
    })
    service(GroupService, {
      listGroups: () => ({
        groups: [
          { group: leads, apps: [{ app: krill, role: grantRole }], members: leadMembers },
          { group: software },
        ],
      }),
      getGroup: ({ id }) => {
        calls.getGroup(id)
        return { group: { group: leads } }
      },
      deleteGroup: ({ id }) => {
        calls.deleteGroup(id)
        return {}
      },
    })
    service(InviteService, {
      listInvites: () => ({}),
      listApprovedEmails: () => ({}),
      addApprovedEmails: (req) => {
        calls.addApprovedEmails(req.emails, toValues(req.attributes))
        return { approvedEmails: req.emails.map((email) => ({ email })) }
      },
      createInvite: (req) => {
        calls.createInvite(req.groupIds)
        if (req.email) calls.sendInvite(req.email)
        return {
          invite: { email: req.email },
          url: `https://auth.test/register?invite=${req.email || 1}`,
        }
      },
    })
    service(AppService, {
      listApps: () => ({ apps: [{ app }] }),
      getApp: () => ({
        app,
        settings: { name: 'Krill' },
        issuer: 'https://auth.test',
        roles: [labeler, admin, viewer],
        groups: [{ group: leads, role: grantRole }],
        preferences: [
          {
            key: 'units',
            label: 'Units',
            type: FieldType.CHOICE,
            choices: [
              { value: 'm', label: 'Meters' },
              { value: 'ft', label: 'Feet' },
            ],
            defaultValue: 'ft',
          },
        ],
      }),
      createApp: () => ({ app, issuer: 'https://auth.test', clientSecret: SECRET }),
      setAppRoles: (req) => {
        calls.setAppRoles(req.roles.map((r) => r.key))
        return {}
      },
    })
    service(AccessService, {
      listUserAccess: () => ({ apps: [{ app, access: graceAccess }], groups: [leads] }),
      listAppAccess: () => ({
        users: [{ user: giddey, email: giddey.email, access: graceAccess }],
      }),
      setUserAccess: ({ userId, appId, own }) => {
        if (ownAdminError) {
          throw new ConnectError(
            'you can’t remove your own admin role; ask another admin',
            Code.FailedPrecondition,
          )
        }
        calls.setUserAccess({
          userId,
          appId,
          own: own && { allowed: own.allowed, roleKeys: own.roleKeys },
        })
        return {}
      },
      setGroupAccess: ({ groupId, appId, allowed, roleKey }) => {
        calls.setGroupAccess({ groupId, appId, allowed, roleKey })
        return {}
      },
    })
  })
  render(<App transport={transport} />)
  return calls
}

const click = (role: string, name: string | RegExp) =>
  fireEvent.click(screen.getByRole(role, { name }))
const pick = async (option: string) => {
  const found = await screen.findByRole('option', { name: option })
  // Comboboxes pick on mouse down, and listboxes on click.
  fireEvent.mouseDown(found)
  fireEvent.click(found)
  await waitFor(() => expect(screen.queryByRole('option')).not.toBeInTheDocument())
}
const choose = async (label: string, option: string) => {
  click('button', label)
  await pick(option)
}
const optionNames = async () =>
  (await screen.findAllByRole('option')).map((option) => option.textContent)

describe('admin', () => {
  afterEach(async () => {
    cleanup()
    queryClient.clear()
    await router.navigate('/')
  })

  it('replaces the signing keys only once it’s confirmed', async () => {
    await router.navigate('/admin/signing-keys')
    const calls = setup()
    await screen.findByText('key-1')
    click('button', 'Replace now')
    const confirm = await screen.findByRole('button', { name: 'Replace keys' })
    expect(calls.replaceSigningKeys).not.toHaveBeenCalled()
    fireEvent.click(confirm)
    await waitFor(() => expect(calls.replaceSigningKeys).toHaveBeenCalledOnce())
  })

  it('shows a new app’s secret once and keeps it nowhere else', async () => {
    await router.navigate('/admin/apps')
    setup()
    fireEvent.click(await screen.findByRole('button', { name: 'New app' }))
    fireEvent.change(await screen.findByRole('textbox', { name: 'Name' }), {
      target: { value: 'Krill' },
    })
    fireEvent.change(screen.getByRole('textbox', { name: 'Sign-in return addresses' }), {
      target: { value: 'https://krill.test/callback' },
    })
    click('button', 'Create app')

    expect(await screen.findByRole('textbox', { name: 'Client secret' })).toHaveValue(SECRET)
    expect(screen.getByRole('textbox', { name: 'Issuer' })).toHaveValue('https://auth.test')
    expect(screen.getByRole('textbox', { name: 'Client ID' })).toHaveValue('krill')
    expect(screen.getByRole('textbox', { name: 'Sign-in return address' })).toHaveValue(
      'https://krill.test/callback',
    )
    expect(screen.getByRole('button', { name: 'Copy client secret' })).toBeInTheDocument()

    // Closing it by accident would lose the secret.
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })
    expect(screen.getByRole('textbox', { name: 'Client secret' })).toBeInTheDocument()

    click('button', 'Done')
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(document.body.innerHTML).not.toContain(SECRET)
    expect(JSON.stringify(router.state.location)).not.toContain(SECRET)
    const kept = [
      ...queryClient.getQueryCache().getAll(),
      ...queryClient.getMutationCache().getAll(),
    ].map((entry) => JSON.stringify(entry.state))
    expect(kept.join()).not.toContain(SECRET)
  })

  it('gives one person specific roles, but not one the app removed', async () => {
    await router.navigate('/admin/users/giddey')
    const { setUserAccess } = setup()
    expect(await screen.findByText('from Leads')).toBeInTheDocument()
    click('button', 'Change access to Krill')
    expect(await screen.findByText('This gives them: Admin, from Leads.')).toBeInTheDocument()

    await choose('Access', 'Specific roles')
    expect(screen.getByRole('checkbox', { name: 'Admin' })).toBeChecked()
    expect(screen.queryByRole('checkbox', { name: /Viewer/ })).not.toBeInTheDocument()
    click('checkbox', 'Labeler')
    click('checkbox', 'Admin')
    click('button', 'Save')
    await waitFor(() =>
      expect(setUserAccess).toHaveBeenCalledWith({
        userId: 'giddey',
        appId: 'krill',
        own: { allowed: true, roleKeys: ['labeler'] },
      }),
    )
  })

  it.each([
    ['No access', { allowed: false, roleKeys: [] }],
    ['Use their groups', undefined],
  ])('saves the choice %s for one person', async (choice, own) => {
    await router.navigate('/admin/apps/krill')
    const { setUserAccess } = setup({
      graceAccess: { allowed: true, roles: [viewer], source: AccessSource.OWN },
    })
    fireEvent.click(await screen.findByRole('button', { name: 'Change access for Josh Giddey' }))
    // Someone who has a removed role keeps it until it's taken away.
    expect(await screen.findByRole('checkbox', { name: /Viewer/ })).toBeChecked()
    await choose('Access', choice)
    click('button', 'Save')
    await waitFor(() =>
      expect(setUserAccess).toHaveBeenCalledWith({ userId: 'giddey', appId: 'krill', own }),
    )
  })

  it('says why your own admin role can’t be removed', async () => {
    await router.navigate('/admin/users/cooper')
    setup({ ownAdminError: true })
    fireEvent.click(await screen.findByRole('button', { name: 'Change access to Krill' }))
    await screen.findByRole('button', { name: 'Access' })
    await choose('Access', 'No access')
    click('button', 'Save')
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'You can’t remove your own admin role; ask another admin',
    )
  })

  it('gives a group a role, but not one the app removed', async () => {
    // A combobox only renders the options that fit, and nothing has a height in jsdom.
    const height = vi.spyOn(HTMLElement.prototype, 'offsetHeight', 'get').mockReturnValue(400)
    onTestFinished(() => height.mockRestore())
    await router.navigate('/admin/apps/krill')
    const { setGroupAccess } = setup()
    const add = await screen.findByRole('button', { name: 'Add group' })
    await waitFor(() => expect(add).toBeEnabled())
    fireEvent.click(add)
    await screen.findByRole('button', { name: 'Role' })
    fireEvent.change(screen.getByRole('combobox', { name: 'Group' }), { target: { value: 's' } })
    expect(await optionNames()).toEqual(['Software'])
    await pick('Software')
    fireEvent.click(await screen.findByRole('button', { name: 'Role' }))
    expect(await optionNames()).toEqual(['No role', 'Labeler', 'Admin'])
    await pick('Labeler')
    click('button', 'Add')
    await waitFor(() =>
      expect(setGroupAccess).toHaveBeenCalledWith({
        groupId: 'software',
        appId: 'krill',
        allowed: true,
        roleKey: 'labeler',
      }),
    )
  })

  it('keeps a removed role on a group that has it', async () => {
    await router.navigate('/admin/apps/krill')
    setup({ grantRole: viewer })
    fireEvent.click(await screen.findByRole('button', { name: 'Change Leads' }))
    const role = await screen.findByRole('button', { name: 'Role' })
    expect(role).toHaveTextContent('Viewer (removed)')
    fireEvent.click(role)
    expect(await optionNames()).toContain('Viewer (removed)')
  })

  it('finds a group by someone in it, and shows them', async () => {
    await router.navigate('/admin/groups')
    setup()
    expect(await screen.findByText('5 people')).toBeVisible()
    expect(screen.getByText('1 deactivated')).toBeVisible()
    expect(screen.queryByRole('link', { name: 'Cooper Flagg' })).toBeNull()
    const search = screen.getByRole('searchbox', { name: 'Search groups' })
    fireEvent.change(search, { target: { value: 'flagg' } })
    expect(await screen.findByRole('link', { name: 'Cooper Flagg' })).toBeVisible()
    expect(screen.queryByRole('link', { name: 'Software' })).toBeNull()
    fireEvent.change(search, { target: { value: 'nobody' } })
    expect(await screen.findByText('No groups match “nobody”')).toBeVisible()
  })

  it('says what a group’s role can do', async () => {
    await router.navigate('/admin/groups')
    setup()
    const grant = await screen.findByRole('link', { name: 'Krill Admin' })
    fireEvent.mouseEnter(grant)
    expect(screen.getByRole('tooltip')).toHaveTextContent('Change settings')
    expect(grant).toHaveAccessibleDescription(/Change settings/)
    fireEvent.keyDown(window, { key: 'Escape' })
    expect(screen.queryByRole('tooltip')).toBeNull()
  })

  it('leaves a deleted group without asking for it again', async () => {
    await router.navigate('/admin/groups/leads')
    const { getGroup } = setup()
    fireEvent.click(await screen.findByRole('button', { name: 'Delete' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Delete group' }))
    await screen.findByText('Leads deleted')
    await screen.findByRole('link', { name: 'Software' })
    expect(getGroup).toHaveBeenCalledTimes(1)
  })

  it('deletes a group from the list', async () => {
    await router.navigate('/admin/groups')
    const { deleteGroup } = setup()
    fireEvent.click(await screen.findByRole('button', { name: 'Options for Leads' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Delete' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Delete group' }))
    await waitFor(() => expect(deleteGroup).toHaveBeenCalledWith('leads'))
  })

  it('saves typed-in roles in their new order', async () => {
    await router.navigate('/admin/apps/krill?tab=roles')
    const { setAppRoles } = setup()
    fireEvent.click(await screen.findByRole('button', { name: 'Move Labeler down' }))
    expect(screen.getByRole('button', { name: 'Move Labeler up' })).toHaveFocus()
    click('button', 'Save roles')
    await waitFor(() => expect(setAppRoles).toHaveBeenCalledWith(['admin', 'labeler']))
  })

  it('shows the preferences an app shares', async () => {
    await router.navigate('/admin/apps/krill?tab=preferences')
    setup()
    expect(await screen.findByText('Units')).toBeVisible()
    expect(screen.getByText('Feet (default)')).toBeVisible()
    expect(screen.getByText('Meters')).toBeVisible()
  })

  it('links everyone in the audit log who still has an account', async () => {
    await router.navigate('/admin/audit')
    setup()
    const person = async (name: string) => (await screen.findByText(name)).closest('a')
    expect(await person('Josh Giddey')).toHaveAttribute('href', '/admin/users/giddey')
    expect(await person('Ace Bailey')).toBeNull()
    expect(await person('Coby White')).toBeNull()
  })

  it('suggests a key for a new attribute', async () => {
    await router.navigate('/admin/attributes')
    const { createAttribute } = setup()
    fireEvent.click(await screen.findByRole('button', { name: 'New attribute' }))
    fireEvent.change(await screen.findByRole('textbox', { name: 'Name' }), {
      target: { value: '2nd T-shirt size!' },
    })
    expect(screen.getByRole('textbox', { name: 'Key' })).toHaveValue('nd_t_shirt_size')
    await choose('Type', 'Choice')
    fireEvent.change(screen.getByRole('textbox', { name: 'Choices' }), {
      target: { value: 'Small\n\n Large ' },
    })
    click('button', 'Create attribute')
    await waitFor(() =>
      expect(createAttribute).toHaveBeenCalledWith({
        key: 'nd_t_shirt_size',
        type: FieldType.CHOICE,
        choices: ['Small', 'Large'],
        shared: false,
      }),
    )
  })

  it('changes and clears someone’s attributes', async () => {
    await router.navigate('/admin/users/giddey')
    const { setUserAttributes } = setup()
    fireEvent.click(await screen.findByRole('button', { name: 'Edit attributes' }))
    const year = await screen.findByRole('spinbutton', { name: 'Graduation year' })
    expect(year).toHaveValue(2027)
    fireEvent.change(year, { target: { value: '' } })
    await choose('Subteam', 'Hull')
    click('button', 'Save')
    await waitFor(() =>
      expect(setUserAttributes).toHaveBeenCalledWith('giddey', { grad: '', subteam: 'Hull' }),
    )
  })

  it('finds people by an attribute', async () => {
    await router.navigate('/admin/users')
    setup()
    await screen.findByRole('columnheader', { name: 'Graduation year' })
    // Nobody has a subteam, so it would only be an empty column.
    expect(screen.queryByRole('columnheader', { name: 'Subteam' })).toBeNull()
    fireEvent.change(screen.getByRole('searchbox', { name: 'Search users' }), {
      target: { value: '2027' },
    })
    await waitFor(() => expect(screen.queryByRole('link', { name: /Cooper Flagg/ })).toBeNull())
    expect(screen.getByRole('link', { name: /Josh Giddey/ })).toBeVisible()
  })

  it('invites people into groups', async () => {
    await router.navigate('/admin/invites')
    const { createInvite } = setup()
    fireEvent.click(await screen.findByRole('button', { name: 'New invite' }))
    fireEvent.click(await screen.findByRole('checkbox', { name: 'Leads' }))
    click('button', 'Create link')
    await waitFor(() => expect(createInvite).toHaveBeenCalledWith(['leads']))
  })

  it('approves a pasted list once its typos are fixed', async () => {
    await router.navigate('/admin/invites?tab=emails')
    const { addApprovedEmails } = setup()
    fireEvent.click(await screen.findByRole('button', { name: 'Approve emails' }))
    const box = await screen.findByRole('textbox', { name: 'Emails' })
    fireEvent.paste(box, {
      clipboardData: {
        getData: () => 'Cooper Flagg <flagg@wisc.edu>\ngiddey@wisc\nflagg@wisc.edu',
      },
    })
    click('button', 'Approve 2 emails')
    expect(addApprovedEmails).not.toHaveBeenCalled()
    click('button', 'Edit giddey@wisc')
    expect(box).toHaveValue('giddey@wisc')
    fireEvent.change(box, { target: { value: 'giddey@wisc.edu' } })
    fireEvent.change(screen.getByRole('spinbutton', { name: 'Graduation year' }), {
      target: { value: '2027' },
    })
    click('button', 'Approve 2 emails')
    await waitFor(() =>
      expect(addApprovedEmails).toHaveBeenCalledWith(['flagg@wisc.edu', 'giddey@wisc.edu'], {
        grad: '2027',
      }),
    )
  })

  it('approves a list too long for one request in batches', async () => {
    await router.navigate('/admin/invites?tab=emails')
    const { addApprovedEmails } = setup()
    fireEvent.click(await screen.findByRole('button', { name: 'Approve emails' }))
    const list = Array.from({ length: 300 }, (_, i) => `player${i}@wisc.edu`)
    fireEvent.paste(await screen.findByRole('textbox', { name: 'Emails' }), {
      clipboardData: { getData: () => list.join('\n') },
    })
    click('button', 'Approve 300 emails')
    await waitFor(() =>
      expect(addApprovedEmails.mock.calls.map(([emails]) => emails)).toEqual([
        list.slice(0, 200),
        list.slice(200),
      ]),
    )
  })

  it('emails each person their own invite and keeps the unsent ones to retry', async () => {
    await router.navigate('/admin/invites')
    const { sendInvite } = setup()
    sendInvite
      .mockImplementationOnce(() => {})
      .mockImplementationOnce(() => {
        throw new ConnectError('could not send the email', Code.Aborted)
      })
    fireEvent.click(await screen.findByRole('button', { name: 'New invite' }))
    const box = await screen.findByRole('textbox', { name: 'Email the link to' })
    await waitFor(() => expect(box).toBeEnabled())
    fireEvent.change(box, { target: { value: 'flagg@wisc.edu, giddey@wisc.edu, ' } })
    click('button', 'Send 2 invites')
    expect(await screen.findByText('1 invite was sent, but not the rest')).toBeVisible()
    expect(screen.queryByRole('button', { name: 'Remove flagg@wisc.edu' })).toBeNull()
    click('button', 'Create and send')
    expect(await screen.findByText('2 invites sent')).toBeVisible()
    expect(sendInvite.mock.calls.flat()).toEqual([
      'flagg@wisc.edu',
      'giddey@wisc.edu',
      'giddey@wisc.edu',
    ])
  })
})
