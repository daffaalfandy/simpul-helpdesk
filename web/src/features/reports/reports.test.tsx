import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { renderApp } from '../../test/renderApp'
import { REPORT_PROJECT_IDS, reportsApi } from '../../test/reportsApi'
import { state, USERS } from '../../test/server'

const SUPERVISOR = USERS['dewi@demo-vendor.test'] ?? null

/** The table row whose header starts with the project's name. */
function projectRow(project: string) {
  const row = screen.getByRole('rowheader', { name: new RegExp(`^${project}`) }).closest('tr')
  if (!row) throw new Error(`no row ${project}`)
  return within(row)
}

function rowHeaders() {
  return screen.getAllByRole('rowheader').map((h) => h.textContent)
}

describe('SLA report', () => {
  let saved: string[]

  beforeEach(() => {
    state.me = SUPERVISOR
    saved = []
    vi.stubGlobal('URL', Object.assign(URL, { createObjectURL: vi.fn(() => 'blob:report'), revokeObjectURL: vi.fn() }))
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
      saved.push(this.download)
    })
  })

  afterEach(() => {
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
  })

  it('opens on the current month with its figures and every project', async () => {
    const { router, container } = renderApp('/reports')
    expect(await screen.findByRole('heading', { name: 'SLA report', level: 1 })).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/reports/sla')
    expect(screen.getByRole('button', { name: 'Reported 1–30 Nov 2026' })).toBeInTheDocument()

    const figures = container.querySelector('dl')
    expect(figures).toHaveTextContent('Tickets38from 3 projects')
    expect(figures).toHaveTextContent('Within SLA89.5%target 90%')
    expect(figures).toHaveTextContent('SLA breaches4tickets that missed a target')
    expect(figures).toHaveTextContent('Projects below target1review with the account manager')

    expect(screen.getByRole('heading', { name: 'By project · 1–30 Nov 2026 (to date)' })).toBeInTheDocument()
    expect(screen.getByRole('table', { name: 'SLA by project' })).toBeInTheDocument()
    expect(screen.getByText('Contract target: 90% of tickets within SLA')).toBeInTheDocument()
    // Busiest first, each project with its client underneath.
    expect(rowHeaders()).toEqual([
      'e-OfficeDinas Kominfo Jambi',
      'WebsiteBappeda Prov. Riau',
      'Legacy portalHiddenBappeda Prov. Riau',
      'Network & infra supportSetda Kab. Muaro Jambi',
    ])
    const eOffice = projectRow('e-Office')
    expect(eOffice.getByText('21 / 9')).toBeInTheDocument()
    expect(eOffice.getByText('14m')).toBeInTheDocument()
    expect(eOffice.getByRole('meter', { name: 'Within SLA' })).toHaveAttribute('aria-valuetext', '93.3% within SLA, target 90%')
    expect(eOffice.queryByText('Hidden')).not.toBeInTheDocument()
    const website = projectRow('Website')
    expect(website.getByText('1h 23m')).toBeInTheDocument()
    expect(website.getByText('Below target')).toBeInTheDocument()
    expect(projectRow('Legacy portal').getByText('Hidden')).toBeInTheDocument()
    const network = projectRow('Network')
    expect(network.getByText('No tickets')).toBeInTheDocument()
    expect(network.getByText('Not set')).toBeInTheDocument()
    expect(network.getByRole('button', { name: 'Download PDF for Network & infra support, Setda Kab. Muaro Jambi' })).toBeInTheDocument()
    expect(screen.getByText('Time spent waiting on the client is excluded from SLA.')).toBeInTheDocument()
  })

  it('counts done and closed tickets apart, per project and in total', async () => {
    renderApp('/reports')
    const table = await screen.findByRole('table', { name: 'SLA by project' })
    expect(within(table).getByRole('columnheader', { name: 'Done / Closed' })).toBeInTheDocument()
    expect(projectRow('e-Office').getByText('18 / 5')).toBeInTheDocument()
    expect(projectRow('Website').getByText('4 / 1')).toBeInTheDocument()
    expect(
      screen.getByText(
        'Done: finished by the support team (22 in total). Closed: ended by the client (6 in total). The rest are still open.',
      ),
    ).toBeInTheDocument()
  })

  it('shows the time tickets spent on hold, and says it is not SLA time', async () => {
    const user = userEvent.setup()
    renderApp('/reports')
    await screen.findByRole('table', { name: 'SLA by project' })
    expect(projectRow('e-Office').getByText('2 tickets · 5h 20m')).toBeInTheDocument()
    expect(projectRow('Website').getByText('None')).toBeInTheDocument()
    expect(screen.getByText("2 tickets were on hold for 5h 20m in total. That time isn't counted in the SLA.")).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'How time on hold is counted' }))
    expect(await screen.findByRole('dialog', { name: 'How time on hold is counted' })).toHaveTextContent("counted on each ticket's own SLA hours")
  })

  it('has no line about holds without any', async () => {
    renderApp('/reports/sla?from=2026-10-01&to=2026-10-31')
    await screen.findByRole('table', { name: 'SLA by project' })
    expect(screen.queryByText(/on hold for/)).not.toBeInTheDocument()
  })

  it('covers the days picked in the calendar, and the current month leaves the URL clean', async () => {
    const user = userEvent.setup()
    const { router } = renderApp('/reports/sla?from=2026-10-01&to=2026-10-31')
    expect(await screen.findByRole('heading', { name: 'By project · 1–31 Oct 2026' })).toBeInTheDocument()
    // A hidden project without tickets on these days is left out.
    expect(screen.queryByRole('rowheader', { name: /^Legacy portal/ })).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Reported 1–31 Oct 2026' }))
    let dialog = await screen.findByRole('dialog', { name: 'Reported between' })
    expect(dialog).toHaveAccessibleDescription(/the Excel file and every project's PDF/)
    await user.click(within(dialog).getByRole('button', { name: /\b5 October 2026/ }))
    await user.click(within(dialog).getByRole('button', { name: 'Next month' }))
    await user.click(within(dialog).getByRole('button', { name: /\b16 November 2026/ }))
    expect(await screen.findByRole('heading', { name: /^By project · 5 Oct.–.16 Nov 2026$/ })).toBeInTheDocument()
    expect(router.state.location.search).toEqual({ from: '2026-10-05', to: '2026-11-16' })
    // e-Office's 71 October tickets and 30 November ones.
    expect(document.querySelector('dl')).toHaveTextContent('Tickets109from 3 projects')
    expect(projectRow('Legacy portal').getByText('Hidden')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: /^Reported 5 Oct.–.16 Nov 2026$/ }))
    dialog = await screen.findByRole('dialog', { name: 'Reported between' })
    await user.click(within(dialog).getByRole('button', { name: 'This month' }))
    expect(await screen.findByRole('heading', { name: 'By project · 1–30 Nov 2026 (to date)' })).toBeInTheDocument()
    await waitFor(() => expect(router.state.location.search).toEqual({}))
  })

  it('offers no day past this month', async () => {
    const user = userEvent.setup()
    renderApp('/reports/sla')
    await user.click(await screen.findByRole('button', { name: 'Reported 1–30 Nov 2026' }))
    const dialog = await screen.findByRole('dialog', { name: 'Reported between' })
    expect(within(dialog).getByRole('button', { name: 'Next month' })).toBeDisabled()
    expect(within(dialog).getByRole('button', { name: 'Previous month' })).toBeEnabled()
  })

  it('says when there are no tickets on the days', async () => {
    renderApp('/reports/sla?from=2026-08-01&to=2026-09-30')
    expect(await screen.findByRole('heading', { name: /^By project · 1 Aug.–.30 Sept 2026$/ })).toBeInTheDocument()
    expect(screen.getAllByText('no tickets on these days')).toHaveLength(2)
  })

  it.each([
    { name: 'a start more than 12 months back', search: `?from=2025-10-31&to=2026-11-30` },
    { name: 'an end past this month', search: '?from=2026-11-01&to=2026-12-01' },
    { name: 'an end before the start', search: '?from=2026-11-10&to=2026-11-01' },
    { name: 'half a range', search: '?to=2026-10-31' },
    { name: 'months, as links had before', search: '?from=2026-10&to=2026-10' },
  ])('opens the current month for days it does not serve ($name)', async ({ search }) => {
    const { router } = renderApp(`/reports/sla${search}`)
    expect(await screen.findByRole('heading', { name: 'By project · 1–30 Nov 2026 (to date)' })).toBeInTheDocument()
    expect(router.state.location.search).toEqual({})
  })

  it.each([
    { name: 'one day', search: '?from=2026-10-05&to=2026-10-05', from: '2026-10-05', to: '2026-10-05', file: '2026-10-05' },
    { name: 'a range', search: '?from=2026-09-10&to=2026-11-16', from: '2026-09-10', to: '2026-11-16', file: '2026-09-10-to-2026-11-16' },
    { name: 'the current month', search: '', from: '2026-11-01', to: '2026-11-30', file: '2026-11-01-to-2026-11-30' },
  ])('downloads the Excel file and a project PDF for the days shown ($name)', async ({ search, from, to, file }) => {
    const user = userEvent.setup()
    renderApp(`/reports/sla${search}`)
    await user.click(await screen.findByRole('button', { name: 'Download Excel' }))
    await waitFor(() => expect(saved).toEqual([`sla-report-${file}.xlsx`]))
    await user.click(projectRow('e-Office').getByRole('button', { name: 'Download PDF for e-Office, Dinas Kominfo Jambi' }))
    await waitFor(() => expect(saved).toHaveLength(2))
    expect(saved[1]).toBe(`sla-report-${file}-${REPORT_PROJECT_IDS.eOffice}.pdf`)
    const query = `?from=${from}&to=${to}`
    expect(reportsApi.requests).toEqual([
      `/api/v1/reports/sla/excel${query}`,
      `/api/v1/reports/sla/projects/${REPORT_PROJECT_IDS.eOffice}/pdf${query}`,
    ])
  })

  it('says when a download fails', async () => {
    reportsApi.failDownloads = true
    const user = userEvent.setup()
    renderApp('/reports/sla')
    await user.click(await screen.findByRole('button', { name: 'Download Excel' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Something went wrong')
    expect(saved).toEqual([])
  })

  it('explains an organization without projects and points to Projects', async () => {
    reportsApi.noProjects = true
    renderApp('/reports/sla')
    expect(await screen.findByRole('heading', { name: 'No projects yet' })).toBeInTheDocument()
    expect(screen.queryByRole('table')).not.toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Add a project' })).toHaveAttribute('href', '/projects')
  })

  it('keeps agents out', async () => {
    state.me = USERS['rina@demo-vendor.test'] ?? null
    const { router } = renderApp('/reports/sla')
    await waitFor(() => expect(router.state.location.pathname).toBe('/board'))
    const nav = await screen.findByRole('navigation', { name: 'Main' })
    expect(nav).not.toHaveTextContent('Reports')
  })
})
