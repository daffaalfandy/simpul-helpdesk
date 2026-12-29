import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it } from 'vitest'

import type { PriorityLevel } from '../../api/client'
import { projectsApi } from '../../test/projectsApi'
import { renderApp } from '../../test/renderApp'
import { state, USERS } from '../../test/server'

const ADMIN = USERS['admin@demo-vendor.test'] ?? null

function puts() {
  return projectsApi.requests.filter((r) => r.method === 'PUT' && r.path.endsWith('/priorities'))
}

async function open() {
  const user = userEvent.setup()
  renderApp('/settings/priorities')
  await screen.findByRole('heading', { name: 'Priorities', level: 2 })
  return user
}

describe('settings › priorities', () => {
  beforeEach(() => {
    state.me = ADMIN
  })

  it('shows the names, the guidance matrix and the way to project SLAs', async () => {
    await open()
    // Empty means the built-in wording, which the placeholder shows.
    expect(screen.getByLabelText('Name for P0')).toHaveValue('')
    expect(screen.getByLabelText('Name for P0')).toHaveAttribute('placeholder', 'Critical')
    expect(screen.getByLabelText('Description for requesters for P4')).toHaveAttribute('placeholder', 'Cosmetic issue, does not affect work')
    expect(screen.getByRole('link', { name: 'Set SLA in Projects' })).toHaveAttribute('href', '/projects')
    const matrix = screen.getByRole('table', { name: 'Priority by impact and urgency' })
    const team = within(matrix).getByRole('row', { name: /Team/ })
    expect(within(team).getAllByRole('cell').map((c) => c.textContent)).toEqual(['P3', 'P2', 'P1'])
    expect(screen.queryByRole('region', { name: 'Unsaved changes' })).not.toBeInTheDocument()
  })

  it('discards edits from the unsaved-changes bar', async () => {
    const user = await open()
    await user.type(screen.getByLabelText('Name for P1'), '!')
    const bar = screen.getByRole('region', { name: 'Unsaved changes' })
    expect(bar).toHaveTextContent('You have unsaved changes to priority names.')
    await user.click(within(bar).getByRole('button', { name: 'Discard' }))
    expect(screen.getByLabelText('Name for P1')).toHaveValue('')
    expect(screen.queryByRole('region', { name: 'Unsaved changes' })).not.toBeInTheDocument()
    expect(puts()).toHaveLength(0)
  })

  it('saves a name of its own, and goes back to the built-in one when it is cleared', async () => {
    const user = await open()
    const save = async () => {
      await user.click(within(screen.getByRole('region', { name: 'Unsaved changes' })).getByRole('button', { name: 'Save changes' }))
      expect(await screen.findByRole('status')).toHaveTextContent('Priority names saved.')
    }
    const saved = (i: number) => (puts()[i]?.body as PriorityLevel[])[0]
    await user.type(screen.getByLabelText('Name for P0'), 'Urgent')
    await save()
    expect(saved(0)).toEqual({ code: 'P0', name: 'Urgent', description: null })
    expect(screen.queryByRole('region', { name: 'Unsaved changes' })).not.toBeInTheDocument()

    await user.clear(screen.getByLabelText('Name for P0'))
    await save()
    expect(saved(1)).toEqual({ code: 'P0', name: null, description: null })
  })
})
