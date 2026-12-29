import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'

import { http } from 'msw'

import { renderApp } from '../../test/renderApp'
import { INVITE_TOKEN, PASSWORD, problem, server, state, USERS } from '../../test/server'

async function signIn(email: string, password = PASSWORD) {
  const user = userEvent.setup()
  await user.type(await screen.findByLabelText('Work email'), email)
  await user.type(screen.getByLabelText('Password'), password)
  await user.click(screen.getByRole('button', { name: 'Sign in' }))
  return user
}

describe('sign in', () => {
  it('shows SimDesk, not an organization', async () => {
    renderApp('/login')
    expect(await screen.findByRole('heading', { name: 'Sign in to SimDesk' })).toBeInTheDocument()
  })

  it('sends agents to the board', async () => {
    const { router } = renderApp('/login')
    await signIn('rina@demo-vendor.test')
    await waitFor(() => expect(router.state.location.pathname).toBe('/board'))
    expect(await screen.findByRole('heading', { level: 1, name: /, Rina$/ })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Account menu for Rina Pratiwi/ })).toHaveTextContent('Agent · L2')
  })

  it('sends requesters to the portal with their client', async () => {
    const { router } = renderApp('/login')
    await signIn('hendra@kominfo-jambi.test')
    await waitFor(() => expect(router.state.location.pathname).toBe('/portal'))
    expect(await screen.findByRole('heading', { level: 1, name: 'Hello, Hendra' })).toBeInTheDocument()
    expect(screen.getByText('Dinas Kominfo Jambi')).toBeInTheDocument()
  })

  it('shows a clear message for wrong credentials', async () => {
    renderApp('/login')
    await signIn('rina@demo-vendor.test', 'wrong-password')
    expect(await screen.findByRole('alert')).toHaveTextContent('Wrong email or password.')
  })

  it('tells the user how long to wait when rate limited', async () => {
    server.use(http.post('*/api/v1/auth/login', () => problem(429, 'rate_limited', { 'Retry-After': '120' })))
    renderApp('/login')
    await signIn('rina@demo-vendor.test')
    expect(await screen.findByRole('alert')).toHaveTextContent('Try again in 2 minutes.')
  })

  it('returns to the page the user asked for', async () => {
    const { router } = renderApp('/login?redirect=%2Fsettings%2Fclients')
    await signIn('admin@demo-vendor.test')
    await waitFor(() => expect(router.state.location.pathname).toBe('/settings/clients'))
  })

  it('ignores redirects to other sites', async () => {
    const { router } = renderApp('/login?redirect=%2F%2Fevil.example')
    await signIn('rina@demo-vendor.test')
    await waitFor(() => expect(router.state.location.pathname).toBe('/board'))
  })
})

describe('route guards', () => {
  it('sends anonymous users to sign in, remembering the page', async () => {
    const { router } = renderApp('/board')
    await waitFor(() => expect(router.state.location.pathname).toBe('/login'))
    expect(router.state.location.search).toEqual({ redirect: '/board' })
  })

  it('keeps requesters out of the agent app', async () => {
    state.me = USERS['hendra@kominfo-jambi.test'] ?? null
    const { router } = renderApp('/board')
    await waitFor(() => expect(router.state.location.pathname).toBe('/portal'))
  })

  it('hides admin-only pages and nav from agents', async () => {
    state.me = USERS['rina@demo-vendor.test'] ?? null
    const { router } = renderApp('/settings')
    await waitFor(() => expect(router.state.location.pathname).toBe('/board'))
    const nav = await screen.findByRole('navigation', { name: 'Main' })
    expect(nav).toHaveTextContent('Board')
    expect(nav).toHaveTextContent('Projects')
    expect(nav).not.toHaveTextContent('Settings')
  })

  it('shows every section to admins', async () => {
    state.me = USERS['admin@demo-vendor.test'] ?? null
    renderApp('/board')
    const nav = await screen.findByRole('navigation', { name: 'Main' })
    for (const item of ['Board', 'Projects', 'Reports', 'Settings']) expect(nav).toHaveTextContent(item)
  })

  it('signs out from the account menu', async () => {
    state.me = USERS['rina@demo-vendor.test'] ?? null
    const { router } = renderApp('/board')
    const user = userEvent.setup()
    await user.click(await screen.findByRole('button', { name: /Account menu/ }))
    await user.click(await screen.findByRole('menuitem', { name: 'Sign out' }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/login'))
    expect(state.me).toBeNull()
  })
})

describe('password reset', () => {
  it('confirms the same way whether or not the account exists', async () => {
    renderApp('/forgot-password')
    const user = userEvent.setup()
    await user.type(await screen.findByLabelText('Work email'), 'ghost@example.test')
    await user.click(screen.getByRole('button', { name: 'Send reset link' }))
    expect(await screen.findByRole('status')).toHaveTextContent('If an account exists for ghost@example.test')
    expect(state.forgotRequests).toEqual(['ghost@example.test'])
  })

  it('reads the token from the link fragment and removes it from the address bar', async () => {
    window.history.replaceState(null, '', '/reset-password#token=valid-token-0123456789abcdef')
    renderApp('/reset-password')
    const user = userEvent.setup()
    await user.type(await screen.findByLabelText('New password'), 'brand-new-password')
    await user.type(screen.getByLabelText('Repeat new password'), 'brand-new-password')
    expect(window.location.hash).toBe('')
    await user.click(screen.getByRole('button', { name: 'Save new password' }))
    expect(await screen.findByRole('status')).toHaveTextContent('signed out everywhere')
    expect(state.resetBodies).toEqual([{ token: 'valid-token-0123456789abcdef', password: 'brand-new-password' }])
  })

  it('checks the new password before sending it', async () => {
    window.history.replaceState(null, '', '/reset-password#token=valid-token-0123456789abcdef')
    renderApp('/reset-password')
    const user = userEvent.setup()
    await user.type(await screen.findByLabelText('New password'), 'short')
    await user.type(screen.getByLabelText('Repeat new password'), 'different')
    await user.click(screen.getByRole('button', { name: 'Save new password' }))
    expect(await screen.findByText('Use at least 10 characters.')).toBeInTheDocument()
    expect(screen.getByText("The passwords don't match.")).toBeInTheDocument()
    expect(state.resetBodies).toEqual([])
  })

  it('says why a guessable password is refused', async () => {
    server.use(http.post('*/api/v1/auth/password/reset', () => problem(400, 'weak_password')))
    window.history.replaceState(null, '', '/reset-password#token=valid-token-0123456789abcdef')
    renderApp('/reset-password')
    const user = userEvent.setup()
    await user.type(await screen.findByLabelText('New password'), 'password123')
    await user.type(screen.getByLabelText('Repeat new password'), 'password123')
    await user.click(screen.getByRole('button', { name: 'Save new password' }))
    expect(await screen.findByRole('alert')).toHaveTextContent("isn't a common one or your email address")
  })

  it('explains an expired link and offers a new one', async () => {
    window.history.replaceState(null, '', '/reset-password#token=expired-token-0123456789abc')
    renderApp('/reset-password')
    const user = userEvent.setup()
    await user.type(await screen.findByLabelText('New password'), 'brand-new-password')
    await user.type(screen.getByLabelText('Repeat new password'), 'brand-new-password')
    await user.click(screen.getByRole('button', { name: 'Save new password' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('invalid or has expired')
    expect(screen.getByRole('link', { name: 'Request a new link' })).toHaveAttribute('href', '/forgot-password')
  })
})

describe('accepting an invite', () => {
  it('sets the first password from the emailed link and signs in', async () => {
    window.history.replaceState(null, '', `/accept-invite#token=${INVITE_TOKEN}`)
    const { router } = renderApp('/accept-invite')
    const user = userEvent.setup()
    expect(await screen.findByRole('heading', { name: 'Set your password' })).toBeInTheDocument()
    expect(window.location.hash).toBe('')
    await user.type(screen.getByLabelText('Password'), 'brand-new-password')
    await user.type(screen.getByLabelText('Repeat password'), 'brand-new-password')
    await user.click(screen.getByRole('button', { name: 'Set password and sign in' }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/board'))
    expect(state.acceptBodies).toEqual([{ token: INVITE_TOKEN, password: 'brand-new-password' }])
  })

  it('says why a guessable password is refused', async () => {
    server.use(http.post('*/api/v1/auth/invite/accept', () => problem(400, 'weak_password')))
    window.history.replaceState(null, '', `/accept-invite#token=${INVITE_TOKEN}`)
    renderApp('/accept-invite')
    const user = userEvent.setup()
    await user.type(await screen.findByLabelText('Password'), 'password123')
    await user.type(screen.getByLabelText('Repeat password'), 'password123')
    await user.click(screen.getByRole('button', { name: 'Set password and sign in' }))
    expect(await screen.findByRole('alert')).toHaveTextContent("isn't a common one or your email address")
  })

  it('says when the link no longer works', async () => {
    window.history.replaceState(null, '', '/accept-invite#token=used-token-0123456789abcdef')
    renderApp('/accept-invite')
    const user = userEvent.setup()
    await user.type(await screen.findByLabelText('Password'), 'brand-new-password')
    await user.type(screen.getByLabelText('Repeat password'), 'brand-new-password')
    await user.click(screen.getByRole('button', { name: 'Set password and sign in' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Ask your administrator to send a new one.')
  })

  it('asks for the emailed link when opened without one', async () => {
    window.history.replaceState(null, '', '/accept-invite')
    renderApp('/accept-invite')
    expect(await screen.findByText('Open this page from the link in your invitation email.')).toBeInTheDocument()
  })
})

describe('first-run setup', () => {
  it('sends people to setup until the first administrator exists', async () => {
    state.install = { ...state.install, setupRequired: true }
    const { router } = renderApp('/board')
    expect(await screen.findByRole('heading', { name: 'Set up SimDesk' })).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/setup')
  })

  it('creates the administrator, then the first organization, and opens Settings › General', async () => {
    state.install = { ...state.install, setupRequired: true }
    const { router } = renderApp('/login')
    const user = userEvent.setup()
    await user.type(await screen.findByLabelText('Your name'), 'Dewi Wulandari')
    await user.type(screen.getByLabelText('Work email'), 'dewi@vendor.test')
    await user.type(screen.getByLabelText('Password'), 'brand-new-password')
    await user.type(screen.getByLabelText('Repeat password'), 'brand-new-password')
    await user.click(screen.getByRole('button', { name: 'Create administrator and continue' }))
    expect(await screen.findByRole('heading', { name: 'Create your first organization' })).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/setup/organization')
    expect(state.setupBodies).toEqual([{ name: 'Dewi Wulandari', email: 'dewi@vendor.test', password: 'brand-new-password' }])

    await user.click(screen.getByRole('button', { name: 'Create organization' }))
    expect(screen.getByText("Enter the organisation's name.")).toBeInTheDocument()
    await user.type(screen.getByRole('textbox', { name: 'Organisation name' }), 'PT Vendor Teknologi')
    await user.type(screen.getByRole('textbox', { name: 'Ticket ID prefix' }), 'vt')
    await user.click(screen.getByRole('button', { name: 'Create organization' }))
    await waitFor(() => expect(router.state.location.pathname).toBe('/settings/general'))
    expect(state.orgBodies).toEqual([{ name: 'PT Vendor Teknologi', ticketPrefix: 'VT', timezone: 'Asia/Jakarta', defaultLanguage: 'id' }])
    expect(await screen.findByRole('button', { name: 'Switch organization, now PT Vendor Teknologi' })).toBeInTheDocument()
  })

  it('sends an administrator without an organization to create one', async () => {
    state.me = { ...USERS['admin@demo-vendor.test']!, organization: null, organizations: [] }
    const { router } = renderApp('/board')
    expect(await screen.findByRole('heading', { name: 'Create your first organization' })).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/setup/organization')
  })

  it('is closed once the install is set up', async () => {
    const { router } = renderApp('/setup')
    expect(await screen.findByRole('heading', { name: 'Sign in to SimDesk' })).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/login')
  })
})
