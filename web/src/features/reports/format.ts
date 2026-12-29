import type { TFunction } from 'i18next'

import { formatDateRange } from '../../lib/dates'
import type { DateRange } from '../../lib/dateRange'
import { compactSpan } from '../tickets/slaFormat'

/**
 * Report times run on business hours, where a day has no single length, so they are written in
 * hours and minutes only: "16m", "5h", "26h 5m".
 */
export function reportSpan(t: TFunction, ms: number): string {
  return compactSpan(t, ms, 0)
}

/** The report's days: "1–30 Nov 2026", or "1–30 Nov 2026 (to date)" while they aren't over. */
export function reportRangeLabel(t: TFunction, range: DateRange, toDate: boolean): string {
  const period = formatDateRange(range.from, range.to)
  return toDate ? t('reports.range.toDate', { period }) : period
}
