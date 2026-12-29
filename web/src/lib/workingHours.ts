import type { TFunction } from 'i18next'

import type { BusinessHours, BusinessHoursInput } from '../api/client'
import { DATE_LOCALE } from '../i18n/locale'
import { zoneAbbreviation } from './dates'
import { weekdayRuns } from './weekdays'

const list = new Intl.ListFormat(DATE_LOCALE, { type: 'conjunction' })

export type WorkingHoursText = {
  /** "08:00 – 17:00 WIB" */
  hours: string
  /** "Monday – Friday" */
  days: string
}

/** Working hours in words, for anywhere a rule about them is explained. */
export function workingHoursText(t: TFunction, h: BusinessHours): WorkingHoursText {
  return {
    hours: t('workingHours.hours', { range: t('common.range', { from: h.opens, to: h.closes }), zone: zoneAbbreviation(h.timezone) }),
    days: list.format(
      weekdayRuns(h.weekdays).map((r) =>
        r.first === r.last
          ? t(`weekday.long.${r.first}`)
          : t('common.range', { from: t(`weekday.long.${r.first}`), to: t(`weekday.long.${r.last}`) }),
      ),
    ),
  }
}

/** Whether two sets of working hours are the same days and times. */
export function sameHours(a: BusinessHoursInput, b: BusinessHoursInput): boolean {
  return (
    a.opens === b.opens && a.closes === b.closes && a.weekdays.length === b.weekdays.length && a.weekdays.every((d) => b.weekdays.includes(d))
  )
}
