import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import type { BusinessHoursInput } from '../../api/client'
import { Checkbox, CheckboxGroup } from '../../components/Checkbox'
import { TimeSelect } from '../../components/TimeSelect'
import { parseClock } from '../../lib/clock'
import { WEEK } from '../../lib/weekdays'

/** Working hours being edited: the fields, and the input to save once they are valid. */
export type HoursDraft = {
  days: string[]
  setDays: (days: string[]) => void
  opens: string
  setOpens: (time: string) => void
  closes: string
  setCloses: (time: string) => void
  /** Minutes from opening to closing; null while closing isn't after opening. */
  length: number | null
  /** What to save; null while a field is wrong. */
  input: BusinessHoursInput | null
}

export function useHoursDraft(initial: BusinessHoursInput): HoursDraft {
  const [days, setDays] = useState<string[]>(initial.weekdays)
  // Times stay "HH:MM" as the API writes them; a day that runs to midnight closes at "24:00".
  const [opens, setOpens] = useState(initial.opens)
  const [closes, setCloses] = useState(initial.closes)
  const openMin = parseClock(opens)
  const closeMin = parseClock(closes)
  const length = openMin !== null && closeMin !== null && openMin < closeMin ? closeMin - openMin : null
  const input = days.length > 0 && length !== null ? { weekdays: WEEK.filter((d) => days.includes(d)), opens, closes } : null
  return { days, setDays, opens, setOpens, closes, setCloses, length, input }
}

/** Working days, opening and closing time: the organisation's (General) or one client's (Clients). */
export function HoursFields({ draft, submitted }: { draft: HoursDraft; submitted: boolean }) {
  const { t } = useTranslation()
  const noDays = submitted && draft.days.length === 0
  return (
    <>
      <CheckboxGroup label={t('settings.hours.days')} value={draft.days} onChange={draft.setDays} inline isInvalid={noDays}>
        {WEEK.map((d) => (
          <Checkbox key={d} value={d}>
            {t(`weekday.long.${d}`)}
          </Checkbox>
        ))}
      </CheckboxGroup>
      {noDays && <p className="text-xs font-semibold text-danger">{t('settings.hours.noDays')}</p>}
      <div className="grid gap-4 sm:grid-cols-2">
        <TimeSelect label={t('settings.hours.opens')} edge="start" value={draft.opens} onChange={draft.setOpens} />
        <TimeSelect
          label={t('settings.hours.closes')}
          edge="end"
          endOfDayLabel={t('settings.hours.endOfDay')}
          value={draft.closes}
          onChange={draft.setCloses}
        />
      </div>
      {submitted && draft.length === null && (
        <p className="text-xs font-semibold text-danger">{t('settings.hours.closesBeforeOpens')}</p>
      )}
    </>
  )
}
