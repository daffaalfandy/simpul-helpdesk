import type { Duration, DurationUnit, ProjectTarget, SlaCalendar, TicketType } from '../../api/client'

export type EffectiveTarget = { firstResponse: Duration; resolution: Duration; calendar: SlaCalendar }

/** The clocks a ticket's SLA can run on, in the order they are offered. */
export const SLA_CALENDARS: readonly SlaCalendar[] = ['business_hours', 'always']

/** The day each clock counts in: working days in working hours, 24 hours around the clock. */
const DAY_UNIT = { business_hours: 'wd', always: 'd' } as const satisfies Record<SlaCalendar, DurationUnit>

const isDays = (d: Duration) => d.unit === 'wd' || d.unit === 'd'

function onClock(d: Duration, calendar: SlaCalendar): Duration {
  return isDays(d) ? { ...d, unit: DAY_UNIT[calendar] } : d
}

/**
 * The targets a new ticket would get: resolve for incidents, deliver for service requests, on the
 * clock chosen for it if that isn't the project's own. Previews the server's rule in
 * api/internal/ticket/snapshot.go.
 */
export function targetFor(target: ProjectTarget, type: TicketType, chosen: SlaCalendar | null = null): EffectiveTarget {
  const eff = {
    firstResponse: target.firstResponse,
    resolution: type === 'request' ? target.deliver : target.resolve,
    calendar: target.calendar,
  }
  if (chosen === null || chosen === target.calendar) return eff
  return { firstResponse: onClock(eff.firstResponse, chosen), resolution: onClock(eff.resolution, chosen), calendar: chosen }
}

/**
 * Targets written in the other clock's days, e.g. "1 working day" on a 24/7 priority. They keep
 * counting their own kind of day, so the form has to say so. Never on a chosen clock.
 */
export function targetsInOtherDays(eff: EffectiveTarget): Duration[] {
  return [eff.firstResponse, eff.resolution].filter((d) => isDays(d) && d.unit !== DAY_UNIT[eff.calendar])
}
