import { fromDate, isSameDay, isSameYear } from '@internationalized/date'

import { dateFormat } from '../i18n/locale'
import { JUST_NOW_MS, MINUTES_PER_HOUR, MS_PER_MINUTE } from './constants'

// Dates from the API are civil dates ("2026-03-01"); format them in UTC so the
// browser's time zone can't shift the day.
const UTC = 'UTC'

function parseISODate(iso: string): Date {
  return new Date(`${iso}T00:00:00Z`)
}

// Formats are options, not formatters: the language, and with it the locale, can change.
const MONTH: Intl.DateTimeFormatOptions = { month: 'short' }
const MONTH_YEAR: Intl.DateTimeFormatOptions = { month: 'short', year: 'numeric' }
const DAY_MONTH: Intl.DateTimeFormatOptions = { day: 'numeric', month: 'short' }
const DAY_MONTH_YEAR: Intl.DateTimeFormatOptions = { day: 'numeric', month: 'short', year: 'numeric' }
const LONG_DATE: Intl.DateTimeFormatOptions = { weekday: 'short', day: 'numeric', month: 'short', year: 'numeric' }
const TODAY: Intl.DateTimeFormatOptions = { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' }
const CLOCK: Intl.DateTimeFormatOptions = { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }

const inZone = (options: Intl.DateTimeFormatOptions, timeZone: string) => dateFormat({ ...options, timeZone })

/** "Mar 2026" */
export function formatMonthYear(iso: string): string {
  return inZone(MONTH_YEAR, UTC).format(parseISODate(iso))
}

/** "Mon, 1 Jun 2026" */
export function formatLongDate(iso: string): string {
  return inZone(LONG_DATE, UTC).format(parseISODate(iso))
}

/**
 * Two calendar days and everything between, written once: "1–30 Nov 2026", "1 Oct – 30 Nov 2026",
 * or "18 Nov 2026" when both are the same day.
 */
export function formatDateRange(from: string, to: string): string {
  return inZone(DAY_MONTH_YEAR, UTC).formatRange(parseISODate(from), parseISODate(to))
}

/** A contract period with both ends: "Jan–Dec 2026" or "Mar 2026–Feb 2027". */
export function formatPeriod(start: string, end: string): string {
  const a = parseISODate(start)
  const b = parseISODate(end)
  if (a.getUTCFullYear() === b.getUTCFullYear()) {
    return `${inZone(MONTH, UTC).format(a)}–${inZone(MONTH_YEAR, UTC).format(b)}`
  }
  return `${inZone(MONTH_YEAR, UTC).format(a)}–${inZone(MONTH_YEAR, UTC).format(b)}`
}

/** Today's year in the browser. */
export function currentYear(now = new Date()): number {
  return now.getFullYear()
}

// Timestamps from the API are instants; show them in the organisation's time zone so
// agents and requesters see the same clock (HANDOFF §6: WIB by default).

/** "08:14", or "08.14" in Indonesian */
export function formatClock(iso: string, timeZone: string): string {
  return inZone(CLOCK, timeZone).format(new Date(iso))
}

/** A time of day from the API ("08:00", up to "24:00") as the language writes it: "08:00", "08.00". */
export function formatTimeOfDay(time: string): string {
  const separator = dateFormat({ ...CLOCK, timeZone: UTC })
    .formatToParts(0)
    .find((p) => p.type === 'literal')
  return time.replace(':', separator?.value ?? ':')
}

/** "12 Nov" */
export function formatDayMonth(iso: string, timeZone: string): string {
  return inZone(DAY_MONTH, timeZone).format(new Date(iso))
}

/** "12 Nov 2026" */
export function formatDayMonthYear(iso: string, timeZone: string): string {
  return inZone(DAY_MONTH_YEAR, timeZone).format(new Date(iso))
}

/** "Thursday, 12 November 2026" in the organisation's time zone. */
export function formatToday(timeZone: string, now = new Date()): string {
  return inZone(TODAY, timeZone).format(now)
}

/** How a timestamp should be written: "Just now", a time today, a date this year, or a full date. */
export type StampKind = 'justNow' | 'today' | 'thisYear' | 'older'

export function stampKind(iso: string, timeZone: string, now = new Date()): StampKind {
  const at = new Date(iso)
  const ageMs = now.getTime() - at.getTime()
  if (ageMs >= 0 && ageMs < JUST_NOW_MS) return 'justNow'
  const a = fromDate(at, timeZone)
  const b = fromDate(now, timeZone)
  if (isSameDay(a, b)) return 'today'
  if (isSameYear(a, b)) return 'thisYear'
  return 'older'
}

/** Indonesian zone names; Intl only knows "GMT+7". */
const ZONE_ABBREVIATIONS: Record<string, string> = {
  'Asia/Jakarta': 'WIB',
  'Asia/Pontianak': 'WIB',
  'Asia/Makassar': 'WITA',
  'Asia/Jayapura': 'WIT',
}

/** "WIB" for Asia/Jakarta, otherwise Intl's short name. */
export function zoneAbbreviation(timeZone: string): string {
  const known = ZONE_ABBREVIATIONS[timeZone]
  if (known) return known
  const part = dateFormat({ timeZone, timeZoneName: 'short' })
    .formatToParts(new Date())
    .find((p) => p.type === 'timeZoneName')
  return part?.value ?? timeZone
}

/** How long ago something happened, for the bell: just now, minutes, hours, yesterday, or a date. */
export type AgoKind = { kind: 'justNow' } | { kind: 'minutes' | 'hours'; count: number } | { kind: 'yesterday' } | { kind: 'date' }

export function agoKind(iso: string, timeZone: string, now = new Date()): AgoKind {
  const at = new Date(iso)
  const ageMs = now.getTime() - at.getTime()
  if (ageMs < JUST_NOW_MS) return { kind: 'justNow' }
  const a = fromDate(at, timeZone)
  const b = fromDate(now, timeZone)
  if (isSameDay(a, b)) {
    const minutes = Math.floor(ageMs / MS_PER_MINUTE)
    return minutes < MINUTES_PER_HOUR
      ? { kind: 'minutes', count: minutes }
      : { kind: 'hours', count: Math.floor(minutes / MINUTES_PER_HOUR) }
  }
  if (isSameDay(a, b.subtract({ days: 1 }))) return { kind: 'yesterday' }
  return { kind: 'date' }
}

/** Whether iso falls on today or yesterday in the zone, else neither. */
export function dayKind(iso: string, timeZone: string, now = new Date()): 'today' | 'yesterday' | 'other' {
  const a = fromDate(new Date(iso), timeZone)
  const b = fromDate(now, timeZone)
  if (isSameDay(a, b)) return 'today'
  if (isSameDay(a, b.subtract({ days: 1 }))) return 'yesterday'
  return 'other'
}
