import { describe, expect, it } from 'vitest'

import type { TicketActivity } from '../../api/client'
import type { PriorityNames } from '../../api/queries'
import i18n from '../../i18n'
import { activityText } from './labels'

const t = i18n.t.bind(i18n)
const level = (name: string) => ({ name, description: '' })
const names = { P0: level('Critical'), P1: level('High'), P2: level('Standard'), P3: level('Low') } as PriorityNames

function entry(over: Partial<TicketActivity>): TicketActivity {
  return {
    id: 'e', at: '2026-12-29T02:00:00Z', actorName: 'Budi', action: 'created', from: null, to: null, reason: null, cause: null,
    channel: null, code: null, items: [], fileCount: 0, slaCalendar: null, ...over,
  }
}

const line = (over: Partial<TicketActivity>, audience: 'agent' | 'requester' = 'agent') =>
  activityText(t, names, entry(over), 'incident', audience)

describe('activity log lines', () => {
  it('tells every step of a hold', () => {
    expect(line({ action: 'sla_held' })).toBe('SLA put on hold by Budi')
    expect(line({ action: 'sla_held', reason: 'waiting for server access' })).toBe('SLA put on hold by Budi: waiting for server access')
    expect(line({ action: 'sla_resumed' })).toBe('SLA resumed by Budi')
    expect(line({ action: 'sla_hold_ended' })).toBe('SLA hold ended when the ticket was done or closed')
  })

  it('says how a ticket was opened: its hours and files', () => {
    expect(line({ channel: 'portal' })).toBe('Created by Budi via client portal')
    expect(line({ channel: 'portal', slaCalendar: 'always', fileCount: 2 })).toBe(
      'Created by Budi via client portal, SLA on 24 hours, with 2 files',
    )
    expect(line({ action: 'reply_added', fileCount: 1 })).toBe('Budi replied, with 1 file')
  })

  it('names followers, also one whose account is gone', () => {
    expect(line({ action: 'follower_added', to: 'Dewi' })).toBe('Budi added Dewi as a follower')
    expect(line({ action: 'follower_removed', from: null })).toBe('Budi removed a colleague as a follower')
  })

  it('names the Definition of Done items', () => {
    expect(line({ action: 'dod_items_done', items: ['uat_approved', 'requester_confirmed'] })).toBe(
      "Definition of Done ticked: the client's UAT approval and the requester's confirmation",
    )
    expect(line({ action: 'dod_items_cleared', items: ['uat_approved'] })).toBe("Definition of Done cleared: the client's UAT approval")
  })

  it('says who closed the ticket, to both sides', () => {
    const closed = { action: 'status_changed', from: 'resolved', to: 'closed', cause: 'closed_by_client' } as const
    expect(line(closed)).toBe('Status changed from Done to Closed: Budi closed the ticket')
    expect(line(closed, 'requester')).toBe('Status changed from Done to Closed: Budi closed the ticket')
  })

  it('uses the status names each audience knows', () => {
    const moved = { action: 'status_changed', from: 'in_progress', to: 'in_uat' } as const
    expect(line(moved)).toBe('Status changed from In progress to In UAT by Budi')
    expect(line(moved, 'requester')).toBe('Status changed from In progress to Ready for your test by Budi')
  })
})
