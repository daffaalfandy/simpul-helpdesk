import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it } from 'vitest'

import { noDod, PROJECT_IDS, uatDod } from '../../test/projectsApi'
import { renderApp } from '../../test/renderApp'
import { clipboardWith, writeRichText } from '../../test/richText'
import { state, USERS } from '../../test/server'
import { IDS } from '../../test/settingsApi'
import { ticketDod, tickets } from '../../test/ticketsApi'

const AGENT = USERS['rina@demo-vendor.test'] ?? null
const SUPERVISOR = USERS['dewi@demo-vendor.test'] ?? null
const REQUESTER = USERS['hendra@kominfo-jambi.test'] ?? null

function lastRequest(method: string, path: string) {
  return [...tickets.requests].reverse().find((r) => r.method === method && r.path.endsWith(path))
}

async function open() {
  const user = userEvent.setup()
  renderApp('/tickets/HD-24871')
  await screen.findByRole('heading', { level: 1, name: 'e-Office login fails for all staff' })
  return user
}

describe('agent ticket detail', () => {
  beforeEach(() => {
    state.me = AGENT
  })

  it('shows the header, the whole conversation and the targets', async () => {
    await open()
    const meta = screen.getByText(/^HD-24871 · Incident · Opened 12 Nov( 2026)?, 08:14 via client portal$/).parentElement as HTMLElement
    expect(within(meta).getByText('P0 · Critical')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Status/ })).toHaveTextContent('In progress')
    const headers = screen.getAllByText('Rina Pratiwi', { selector: 'strong' }).map((el) => el.parentElement?.textContent)
    expect(headers).toContain('Internal note · Rina Pratiwi (not visible to client)')
    expect(screen.getByText("Matches last night's SSO patch.")).toBeInTheDocument()
    const sla = screen.getByRole('region', { name: 'SLA · P0 · e-Office project' })
    expect(within(sla).getByText('First response · 15m')).toBeInTheDocument()
    expect(within(sla).getByText(/^Sent /)).toBeInTheDocument()
    expect(within(sla).getByText('Resolution · 4h')).toBeInTheDocument()
    expect(within(sla).getByText('Runs 24/7')).toBeInTheDocument()
    expect(within(sla).getByText("Time waiting for the client's reply or test doesn't count.")).toBeInTheDocument()
    const properties = screen.getByRole('heading', { name: 'Properties' }).closest('section') as HTMLElement
    expect(within(properties).getByRole('link', { name: 'e-Office' })).toHaveAttribute('href', `/projects/${PROJECT_IDS.eOffice}`)
    const log = screen.getByRole('heading', { name: 'Activity log' }).closest('section') as HTMLElement
    expect(await within(log).findByText('Created by Hendra Gunawan via client portal, with 1 file')).toBeInTheDocument()
    expect(within(log).getByText('Assigned to Rina Pratiwi by Rina Pratiwi')).toBeInTheDocument()
  })

  it('sends replies and internal notes from the tabs', async () => {
    const user = await open()
    const tabs = screen.getByRole('tablist', { name: 'Message type' })
    expect(within(tabs).getByRole('tab', { name: 'Reply to client' })).toHaveAttribute('aria-selected', 'true')
    await user.click(screen.getByRole('button', { name: 'Send reply' }))
    expect(await screen.findByText('Write a message first.')).toBeInTheDocument()

    await user.click(within(tabs).getByRole('tab', { name: 'Internal note' }))
    await writeRichText(user, screen.getByRole('textbox', { name: 'Note for the support team only' }), 'Ask Adi to revert')
    await user.click(screen.getByRole('button', { name: 'Save note' }))
    await waitFor(() =>
      expect(lastRequest('POST', '/tickets/HD-24871/messages')?.body).toEqual({
        visibility: 'internal',
        body: 'Ask Adi to revert',
        attachmentIds: [],
      }),
    )
    expect(await screen.findByText('Ask Adi to revert')).toBeInTheDocument()
  })

  it('shows a pasted screenshot in the reply and sends it with the message', async () => {
    const user = await open()
    const editor = screen.getByRole('textbox', { name: 'Message to Hendra Gunawan' })
    await writeRichText(user, editor, 'See the error:')
    const png = () => new File(['png'], 'image.png', { type: 'image/png' })
    fireEvent.paste(editor, { clipboardData: clipboardWith(png()) })
    fireEvent.paste(editor, { clipboardData: clipboardWith(png()) })

    const shots = await within(editor).findAllByRole('img', { name: /^pasted-image-\d{8}-\d{6}\.png$/ })
    expect(shots).toHaveLength(2)
    await waitFor(() => expect(screen.queryByText('Uploading…')).not.toBeInTheDocument())
    // Removing the file takes its picture out of the text too.
    await user.click(screen.getAllByRole('button', { name: /^Remove pasted-image-/ })[1] as HTMLElement)
    await waitFor(() => expect(within(editor).getAllByRole('img')).toHaveLength(1))

    await user.click(screen.getByRole('button', { name: 'Send reply' }))
    await waitFor(() => expect(lastRequest('POST', '/tickets/HD-24871/messages')).toBeDefined())
    const sent = lastRequest('POST', '/tickets/HD-24871/messages')?.body as { body: string; attachmentIds: string[] }
    expect(sent.attachmentIds).toHaveLength(1)
    expect(sent.body).toMatch(new RegExp(`^See the error:(\\\\| {2})?\\n!\\[pasted-image-[\\d-]+\\.png\\]\\(attachment:${sent.attachmentIds[0]}\\)$`))
  })

  it('changes status with the hint shown', async () => {
    const user = await open()
    await user.click(screen.getByRole('button', { name: /Status$/ }))
    const option = await screen.findByRole('option', { name: /Waiting on client/ })
    expect(option).toHaveTextContent('Pauses the SLA clock')
    expect(screen.queryByRole('option', { name: /Closed/ })).not.toBeInTheDocument()
    await user.click(option)
    await waitFor(() => expect(lastRequest('PUT', '/tickets/HD-24871/status')?.body).toEqual({ status: 'waiting_on_client', from: 'in_progress' }))
    expect(
      await screen.findByText('Status changed from In progress to Waiting on client by Rina Pratiwi'),
    ).toBeInTheDocument()
  })

  it('unassigns', async () => {
    const user = await open()
    await user.click(screen.getByRole('button', { name: /Assignee$/ }))
    await user.click(await screen.findByRole('option', { name: 'Unassigned' }))
    await waitFor(() => expect(lastRequest('PUT', '/tickets/HD-24871/assignee')?.body).toEqual({ assigneeId: null }))
  })

  it('lets an agent take an unassigned ticket, and offers no one else', async () => {
    const user = userEvent.setup()
    renderApp('/tickets/HD-24900')
    await screen.findByRole('heading', { level: 1, name: 'SIPD export times out' })
    await user.click(screen.getByRole('button', { name: /Assignee$/ }))
    const options = await screen.findAllByRole('option')
    expect(options.map((o) => o.textContent)).toEqual(['Unassigned', 'Assign to me'])
    await user.click(screen.getByRole('option', { name: 'Assign to me' }))
    await waitFor(() => expect(lastRequest('PUT', '/tickets/HD-24900/assignee')?.body).toEqual({ assigneeId: AGENT?.id }))
    expect(await screen.findByRole('button', { name: /Rina Pratiwi.*Assignee$/ })).toBeEnabled()
    expect(lastRequest('GET', '/assignees')).toBeUndefined()
  })

  it("leaves a colleague's ticket to supervisors", async () => {
    renderApp('/tickets/HD-24910')
    await screen.findByRole('heading', { level: 1, name: 'Router config backup' })
    const field = screen.getByRole('button', { name: /Assignee$/ })
    expect(field).toBeDisabled()
    expect(field).toHaveTextContent('Adi Saputra')
    expect(screen.getByText('A colleague has this ticket. Only a supervisor or administrator can reassign it.')).toBeInTheDocument()
  })

  it('says why when a colleague took the ticket first', async () => {
    const user = userEvent.setup()
    renderApp('/tickets/HD-24900')
    await screen.findByRole('heading', { level: 1, name: 'SIPD export times out' })
    const sipd = tickets.tickets.find((x) => x.key === 'HD-24900')
    if (sipd) sipd.assignee = { id: IDS.adi, name: 'Adi Saputra' }
    await user.click(screen.getByRole('button', { name: /Assignee$/ }))
    await user.click(await screen.findByRole('option', { name: 'Assign to me' }))
    expect(
      await screen.findByText('You can take an unassigned ticket or release your own. Ask a supervisor to assign anyone else.'),
    ).toBeInTheDocument()
    expect(await screen.findByRole('button', { name: /Adi Saputra.*Assignee$/ })).toBeDisabled()
  })

  it('lets a supervisor give the ticket to anyone who works the client', async () => {
    state.me = SUPERVISOR
    const user = await open()
    await user.click(screen.getByRole('button', { name: /Assignee$/ }))
    expect(await screen.findByRole('option', { name: /Rina Pratiwi/ })).toBeInTheDocument()
    await user.click(screen.getByRole('option', { name: /Adi Saputra/ }))
    await waitFor(() => expect(lastRequest('PUT', '/tickets/HD-24871/assignee')?.body).toEqual({ assigneeId: IDS.adi }))
    expect(lastRequest('GET', '/assignees')).toBeDefined()
  })

  it('asks for a reason before changing priority', async () => {
    const user = await open()
    await user.click(screen.getByRole('button', { name: /Priority$/ }))
    await user.click(await screen.findByRole('option', { name: 'P1 · High' }))
    const dialog = await screen.findByRole('alertdialog', { name: 'Change priority to P1 · High?' })
    const confirm = within(dialog).getByRole('button', { name: 'Change priority' })
    expect(confirm).toBeDisabled()
    await user.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument())
    expect(lastRequest('PUT', '/tickets/HD-24871/priority')).toBeUndefined()

    await user.click(screen.getByRole('button', { name: /Priority$/ }))
    await user.click(await screen.findByRole('option', { name: 'P1 · High' }))
    const again = await screen.findByRole('alertdialog')
    await user.type(within(again).getByRole('textbox'), 'Only one department affected')
    await user.click(within(again).getByRole('button', { name: 'Change priority' }))
    await waitFor(() =>
      expect(lastRequest('PUT', '/tickets/HD-24871/priority')?.body).toEqual({
        priority: 'P1',
        reason: 'Only one department affected',
      }),
    )
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument())
  })

  it("shows the ticket's Definition of Done with what is still pending", async () => {
    await open()
    const card = screen.getByRole('region', { name: 'Definition of Done' })
    expect(card).toHaveTextContent('0 of 1 done')
    const which = within(card).getByRole('radiogroup', { name: 'Which Definition of Done applies' })
    expect(within(which).getByRole('radio', { name: /Project default/ })).toBeChecked()
    const item = within(within(card).getByRole('list', { name: 'Checklist' })).getByRole('listitem')
    expect(item).toHaveTextContent('UAT approved by client')
    expect(item).toHaveTextContent('Asked of Hendra Gunawan when the ticket moves to In UAT')
    expect(within(item).getByRole('img', { name: 'Not done yet' })).toBeInTheDocument()
    expect(card).toHaveTextContent('Move the ticket to In UAT when the fix is ready; the client is asked to test.')
  })

  it('guards resolving with the Definition of Done unmet', async () => {
    const user = await open()
    await user.click(screen.getByRole('button', { name: /Status$/ }))
    await user.click(await screen.findByRole('option', { name: /^Done/ }))
    const guard = await screen.findByRole('alertdialog', { name: 'Resolve HD-24871 without meeting its Definition of Done?' })
    expect(guard).toHaveTextContent("This ticket's project needs the client's UAT approval before it resolves.")
    expect(within(guard).getByRole('button', { name: 'Resolve anyway' })).toBeDisabled()
    await user.click(within(guard).getByRole('button', { name: 'Keep where it is' }))
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument())
    expect(lastRequest('PUT', '/tickets/HD-24871/status')).toBeUndefined()

    // The header button opens the same guard.
    await user.click(screen.getByRole('button', { name: 'Resolve without DoD…' }))
    const again = await screen.findByRole('alertdialog')
    await user.type(within(again).getByRole('textbox', { name: /Reason/ }), 'Client confirmed by phone')
    await user.click(within(again).getByRole('button', { name: 'Resolve anyway' }))
    await waitFor(() =>
      expect(lastRequest('PUT', '/tickets/HD-24871/status')?.body).toEqual({
        status: 'resolved',
        from: 'in_progress',
        reason: 'Client confirmed by phone',
      }),
    )
    expect(
      await screen.findByText('Resolved by Rina Pratiwi without meeting the Definition of Done: Client confirmed by phone'),
    ).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Resolve without DoD…' })).not.toBeInTheDocument()
  })

  it('resolves without the guard when the Definition of Done is only guidance', async () => {
    const t = tickets.tickets.find((x) => x.key === 'HD-24871')
    if (!t) throw new Error('fixture missing')
    t.dod = ticketDod(uatDod, undefined, { mandatory: false })
    const user = await open()
    const card = screen.getByRole('region', { name: 'Definition of Done' })
    expect(card).toHaveTextContent('0 of 1 done')
    expect(card).toHaveTextContent('Guidance only: anyone can resolve this ticket without meeting it.')
    expect(screen.queryByRole('button', { name: 'Resolve without DoD…' })).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: /Status$/ }))
    await user.click(await screen.findByRole('option', { name: /^Done/ }))
    await waitFor(() => expect(lastRequest('PUT', '/tickets/HD-24871/status')?.body).toEqual({ status: 'resolved', from: 'in_progress' }))
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
  })

  it('says the client closed the ticket instead of asking for a test, and takes no changes', async () => {
    const t = tickets.tickets.find((x) => x.key === 'HD-24871')
    if (!t) throw new Error('fixture missing')
    Object.assign(t, { status: 'closed', allowedStatuses: [], closedAt: t.updatedAt, resolvedAt: t.updatedAt })
    await open()
    const card = screen.getByRole('region', { name: 'Definition of Done' })
    expect(card).toHaveTextContent('The client closed this ticket, so its Definition of Done no longer applies.')
    expect(card).not.toHaveTextContent('Move the ticket to In UAT')
    expect(screen.getByRole('button', { name: /Status$/ })).toBeDisabled()
    expect(screen.queryByRole('button', { name: 'Close ticket' })).not.toBeInTheDocument()
  })

  it('shows the commit that put the code on the branch, and what is still waiting', async () => {
    const t = tickets.tickets.find((x) => x.key === 'HD-24871')
    if (!t) throw new Error('fixture missing')
    const config = { ...uatDod, codeOnBranch: { enabled: true, branch: 'main' } }
    const dod = ticketDod(config, undefined, { hasRepository: true })
    const commitURL = 'https://github.com/vendor-id/eoffice-jambi/commit/a1f9c2e'
    t.dod = {
      ...dod,
      items: dod.items.map((i) =>
        i.item === 'code_on_branch' ? { ...i, doneAt: '2026-11-12T03:00:00Z', commit: { sha: 'a1f9c2e', url: commitURL } } : i,
      ),
      pending: ['uat_approved'],
    }
    await open()
    const card = screen.getByRole('region', { name: 'Definition of Done' })
    expect(card).toHaveTextContent('1 of 2 done')
    expect(card).toHaveTextContent('Code on main + UAT')
    const [code, uat] = within(within(card).getByRole('list', { name: 'Checklist' })).getAllByRole('listitem')
    expect(code).toHaveTextContent('Code reached main')
    expect(code).toHaveTextContent(/a1f9c2e.*reached main ·/)
    expect(within(code!).getByRole('link', { name: /a1f9c2e/ })).toHaveAttribute('href', commitURL)
    expect(within(code!).getByRole('img', { name: 'Done' })).toBeInTheDocument()
    expect(uat).toHaveTextContent('UAT approved by client')
  })

  it('says what code on the branch waits for, and when it is paused', async () => {
    const t = tickets.tickets.find((x) => x.key === 'HD-24871')
    if (!t) throw new Error('fixture missing')
    const config = { ...noDod, codeOnBranch: { enabled: true, branch: 'release/2026.11' } }
    t.dod = ticketDod(config, undefined, { hasRepository: true })
    const user = await open()
    const card = screen.getByRole('region', { name: 'Definition of Done' })
    expect(card).toHaveTextContent('Ticks when a commit naming HD-24871 reaches release/2026.11')
    expect(card).toHaveTextContent('Resolve it by hand once a commit naming it reaches release/2026.11.')
    // Mandatory: resolving before the code is there still needs the guard.
    expect(screen.getByRole('button', { name: 'Resolve without DoD…' })).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Resolve without DoD…' }))
    const guard = await screen.findByRole('alertdialog')
    expect(guard).toHaveTextContent("This ticket's project needs the fix reaching its branch before it resolves.")
  })

  it("pauses code on the branch while the ticket's project has no repository", async () => {
    const t = tickets.tickets.find((x) => x.key === 'HD-24871')
    if (!t) throw new Error('fixture missing')
    t.dod = ticketDod({ ...uatDod, codeOnBranch: { enabled: true, branch: 'main' } })
    const user = await open()
    const card = screen.getByRole('region', { name: 'Definition of Done' })
    expect(card).toHaveTextContent('0 of 1 done')
    expect(card).toHaveTextContent("Code on main doesn't apply: the project has no repository.")

    await user.click(within(card).getByRole('radio', { name: /Custom for this ticket/ }))
    const dialog = await screen.findByRole('dialog', { name: 'A Definition of Done for HD-24871' })
    expect(within(dialog).getByRole('checkbox', { name: /Code reached a branch/ })).toBeDisabled()
    expect(within(dialog).getByRole('checkbox', { name: /Code reached a branch/ })).not.toBeChecked()
  })

  it('gives the ticket its own Definition of Done with a reason, and returns to the project one', async () => {
    const user = await open()
    const card = screen.getByRole('region', { name: 'Definition of Done' })
    await user.click(within(card).getByRole('radio', { name: /Custom for this ticket/ }))
    const dialog = await screen.findByRole('dialog', { name: 'A Definition of Done for HD-24871' })
    await user.click(within(dialog).getByRole('checkbox', { name: /UAT approved by the client/ }))
    expect(dialog).toHaveTextContent('Done means: nothing automatic. An agent resolves each ticket by hand.')
    await user.click(within(dialog).getByRole('button', { name: 'Use for this ticket' }))
    expect(within(dialog).getByText('Give a reason.')).toBeInTheDocument()
    await user.type(within(dialog).getByRole('textbox', { name: /Reason/ }), 'P0 hotfix, no UAT')
    await user.click(within(dialog).getByRole('button', { name: 'Use for this ticket' }))

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    const body = lastRequest('PUT', '/tickets/HD-24871/dod')?.body as { dod: { uat: { enabled: boolean } }; reason: string }
    expect(body.dod.uat.enabled).toBe(false)
    expect(body.reason).toBe('P0 hotfix, no UAT')
    const updated = screen.getByRole('region', { name: 'Definition of Done' })
    expect(within(updated).getByRole('radio', { name: /Custom for this ticket/ })).toBeChecked()
    expect(updated).toHaveTextContent('Reason: P0 hotfix, no UAT')
    expect(updated).toHaveTextContent('Nothing automatic: an agent resolves this ticket by hand.')
    expect(screen.queryByRole('button', { name: 'Resolve without DoD…' })).not.toBeInTheDocument()

    await user.click(within(updated).getByRole('radio', { name: /Project default/ }))
    const reset = await screen.findByRole('alertdialog', { name: "Use the project's Definition of Done again?" })
    await user.click(within(reset).getByRole('button', { name: "Use the project's" }))
    await waitFor(() => expect(lastRequest('PUT', '/tickets/HD-24871/dod')?.body).toEqual({ dod: null }))
    expect(await screen.findByRole('button', { name: 'Resolve without DoD…' })).toBeInTheDocument()
  })

  it('shows the code that named the ticket', async () => {
    await open()
    const code = await screen.findByRole('region', { name: 'Code activity' })
    expect(within(code).getByRole('link', { name: /GitHub · vendor-id\/eoffice-jambi/ })).toHaveAttribute(
      'href',
      'https://github.com/vendor-id/eoffice-jambi',
    )
    const commits = within(code).getByRole('list', { name: 'Commits' })
    expect(within(commits).getAllByRole('listitem')[0]).toHaveTextContent('a1f9c2e')
    expect(within(commits).getByText('Fix HD-24871: revert SSO token TTL to 8h')).toBeInTheDocument()
    // Where the fix has landed so far: its branch, then main.
    const [fixBranches] = within(commits).getAllByRole('list', { name: 'Branches it reached' })
    expect(within(fixBranches!).getAllByRole('listitem').map((li) => li.textContent)).toEqual(['fix/HD-24871-sso', 'main'])
  })

  it('leaves code activity out for a project without a repository and no code', async () => {
    renderApp('/tickets/HD-24859')
    await screen.findByRole('heading', { level: 1 })
    await screen.findByRole('heading', { name: 'Activity log' })
    expect(screen.queryByRole('region', { name: 'Code activity' })).not.toBeInTheDocument()
  })

  it('shows not found for unknown keys', async () => {
    renderApp('/tickets/HD-1')
    expect(await screen.findByRole('heading', { name: 'Ticket not found' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Back to board' })).toBeInTheDocument()
  })

  it('sends requesters to the portal', async () => {
    state.me = REQUESTER
    const { router } = renderApp('/tickets/HD-24871')
    await waitFor(() => expect(router.state.location.pathname).toBe('/portal'))
  })
})

describe('live SLA on the ticket', () => {
  const MINUTE = 60_000
  const DAY = 24 * 60 * MINUTE

  function setClocks() {
    const t = tickets.tickets.find((x) => x.key === 'HD-24871')
    if (!t) throw new Error('no fixture')
    t.sla.firstResponseClock = { phase: 'met', usedMs: 8 * MINUTE, budgetMs: 15 * MINUTE, remainingMs: 7 * MINUTE, dayMs: DAY, dueAt: null, metAt: '2026-11-12T01:22:00Z' }
    t.sla.resolutionClock = { phase: 'breached', usedMs: 252 * MINUTE, budgetMs: 240 * MINUTE, remainingMs: -12 * MINUTE, dayMs: DAY, dueAt: '2026-11-12T05:14:00Z', metAt: null }
  }

  it('shows each clock with a bar to agents', async () => {
    state.me = AGENT
    setClocks()
    await open()
    const sla = screen.getByRole('region', { name: 'SLA · P0 · e-Office project' })
    expect(within(sla).getByText('Met in 8m')).toBeInTheDocument()
    expect(within(sla).getByText('Breached 12m')).toBeInTheDocument()
    const bars = within(sla).getAllByRole('meter')
    expect(bars.map((b) => b.getAttribute('aria-valuenow'))).toEqual(['53', '100'])
    expect(bars[1]).toHaveAttribute('aria-valuetext', 'Breached 12m')
  })

  it('says which hours count, and that chosen ones stay through a priority change', async () => {
    state.me = AGENT
    const t = tickets.tickets.find((x) => x.key === 'HD-24871')
    if (!t) throw new Error('no fixture')
    t.sla = { ...t.sla, calendar: 'business_hours', calendarChosen: true }
    const user = await open()
    expect(screen.getByText('Working hours, Monday – Friday, 08:00 – 17:00 WIB, chosen when the ticket was created')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: /Priority$/ }))
    await user.click(await screen.findByRole('option', { name: 'P1 · High' }))
    expect(await screen.findByRole('alertdialog')).toHaveTextContent('This ticket stays on working hours, as chosen when it was created.')
  })

  it('puts the SLA on hold with a reason and resumes it', async () => {
    state.me = AGENT
    setClocks()
    const user = await open()
    const sla = screen.getByRole('region', { name: 'SLA · P0 · e-Office project' })
    await user.click(within(sla).getByRole('button', { name: 'When to use a hold' }))
    expect(await screen.findByRole('dialog', { name: 'When to use a hold' })).toHaveTextContent('Both the client and the support team can hold and resume.')
    await user.keyboard('{Escape}')

    await user.click(within(sla).getByRole('button', { name: 'Put SLA on hold' }))
    const dialog = await screen.findByRole('alertdialog', { name: "Put this ticket's SLA on hold?" })
    expect(dialog).toHaveTextContent("replies and status changes don't restart them")
    expect(dialog).not.toHaveTextContent('test deadline')
    const confirm = within(dialog).getByRole('button', { name: 'Put on hold' })
    expect(confirm).toBeDisabled()
    await user.type(within(dialog).getByRole('textbox', { name: /Reason \(the client sees this\)/ }), 'Waiting for server access')
    await user.click(confirm)

    expect(await within(sla).findByText(/^On hold since .* by Rina Pratiwi$/)).toBeInTheDocument()
    expect(lastRequest('POST', '/tickets/HD-24871/sla/hold')?.body).toEqual({ reason: 'Waiting for server access' })
    expect(within(sla).getByText('Reason: Waiting for server access')).toBeInTheDocument()
    expect(within(sla).getByText('No SLA time is counted until someone resumes it.')).toBeInTheDocument()
    // The resolution clock was breached before the hold.
    expect(within(sla).getByText('A target missed before the hold stays missed.')).toBeInTheDocument()

    await user.click(within(sla).getByRole('button', { name: 'Resume SLA' }))
    expect(await within(sla).findByRole('status')).toHaveTextContent(/^SLA resumed\.$/)
    expect(within(sla).getByRole('button', { name: 'Put SLA on hold' })).toBeInTheDocument()
  })

  it('lets the requester hold without a reason, and says what still pauses the clock', async () => {
    const user = userEvent.setup()
    state.me = REQUESTER
    const t = tickets.tickets.find((x) => x.key === 'HD-24871')
    if (!t) throw new Error('no fixture')
    t.status = 'in_uat'
    t.uat = { autoApproveAt: '2026-11-18T08:00:00Z', canAnswer: true, instructions: null }
    renderApp('/portal/tickets/HD-24871')
    const card = (await screen.findByRole('heading', { name: 'Service level (P0)' })).closest('section') as HTMLElement
    await user.click(within(card).getByRole('button', { name: 'Put SLA on hold' }))
    const dialog = await screen.findByRole('alertdialog')
    expect(within(dialog).queryByRole('textbox')).not.toBeInTheDocument()
    expect(dialog).toHaveTextContent("The test deadline of 18 Nov doesn't move.")
    await user.click(within(dialog).getByRole('button', { name: 'Put on hold' }))
    expect(await within(card).findByText(/^On hold since .* by Hendra Gunawan$/)).toBeInTheDocument()
    // The client's log says so too, and what it leaves out.
    const log = screen.getByRole('heading', { name: 'Activity log' }).closest('section') as HTMLElement
    expect(await within(log).findByText('SLA put on hold by Hendra Gunawan')).toBeInTheDocument()
    expect(within(log).getByText(/The support team's internal work isn't listed here/)).toBeInTheDocument()
    expect(lastRequest('POST', '/tickets/HD-24871/sla/hold')?.body).toEqual({})
    await user.click(within(card).getByRole('button', { name: 'Resume SLA' }))
    expect(await within(card).findByRole('status')).toHaveTextContent(
      'SLA resumed. The resolution clock stays paused while the ticket waits for your test.',
    )
  })

  it('says so when someone else resumed first, and offers no hold on a done ticket', async () => {
    state.me = AGENT
    const t = tickets.tickets.find((x) => x.key === 'HD-24871')
    if (!t) throw new Error('no fixture')
    t.sla = { ...t.sla, hold: { since: '2026-11-12T03:00:00Z', by: 'Hendra Gunawan', reason: null } }
    const user = await open()
    t.sla = { ...t.sla, hold: null }
    await user.click(screen.getByRole('button', { name: 'Resume SLA' }))
    expect(await screen.findByText(/isn't on hold any more/)).toBeInTheDocument()
    expect(await screen.findByRole('button', { name: 'Put SLA on hold' })).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: /Priority$/ }))
    await user.keyboard('{Escape}')
    t.status = 'resolved'
    t.allowedStatuses = ['in_progress']
    renderApp('/tickets/HD-24871')
    await waitFor(() => expect(screen.getAllByRole('region', { name: /^SLA/ })).toHaveLength(2))
    const second = screen.getAllByRole('region', { name: /^SLA/ })[1] as HTMLElement
    expect(within(second).queryByRole('button', { name: 'Put SLA on hold' })).not.toBeInTheDocument()
  })

  it('shows requesters where things stand, not deadlines', async () => {
    state.me = REQUESTER
    setClocks()
    renderApp('/portal/tickets/HD-24871')
    const card = (await screen.findByRole('heading', { name: 'Service level (P0)' })).closest('section') as HTMLElement
    expect(within(card).getByText('Met · 8m')).toBeInTheDocument()
    expect(within(card).getByText('In progress')).toBeInTheDocument()
    expect(within(card).queryByText(/Breached/)).not.toBeInTheDocument()
  })

  it('says a move pauses the clock only when the project pauses it', async () => {
    state.me = AGENT
    const t = tickets.tickets.find((x) => x.key === 'HD-24871')
    if (t) t.sla.pauseOnWaitingClient = false
    const user = await open()
    await user.click(screen.getByRole('button', { name: /Status$/ }))
    const option = await screen.findByRole('option', { name: /Waiting on client/ })
    expect(option).not.toHaveTextContent('Pauses the SLA clock')
  })
})

describe('a refused status change', () => {
  it('shows the status someone else set, so the next try starts from it', async () => {
    state.me = AGENT
    const user = await open()
    const t = tickets.tickets.find((x) => x.key === 'HD-24871')
    if (t) t.status = 'waiting_on_client' // a teammate moved it meanwhile
    await user.click(screen.getByRole('button', { name: /Status$/ }))
    await user.click(await screen.findByRole('option', { name: /In UAT/ }))
    expect(await screen.findByRole('alert')).toBeInTheDocument()
    await waitFor(() => expect(screen.getByRole('button', { name: /Status$/ })).toHaveTextContent('Waiting on client'))
  })

  it('reads an overdue clock as breached before the scan flags it', async () => {
    state.me = AGENT
    const t = tickets.tickets.find((x) => x.key === 'HD-24871')
    if (t) {
      t.sla.resolutionClock = {
        phase: 'running', usedMs: 243 * 60_000, budgetMs: 240 * 60_000, remainingMs: -3 * 60_000,
        dayMs: 24 * 3_600_000, dueAt: null, metAt: null,
      }
    }
    await open()
    const sla = screen.getByRole('region', { name: 'SLA · P0 · e-Office project' })
    expect(within(sla).getByText('Breached 3m')).toBeInTheDocument()
  })
})
