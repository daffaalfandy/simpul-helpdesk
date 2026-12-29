import { useTranslation } from 'react-i18next'

import type { BusinessHours, ProjectTarget, SlaCalendar, TicketSla, TicketType } from '../../api/client'
import { Pill } from '../../components/Badges'
import { Dropdown } from '../../components/Dropdown'
import { InfoTip } from '../../components/InfoTip'
import { OptionCard, OptionCardGroup } from '../../components/OptionCard'
import { formatTarget } from '../../lib/formatDuration'
import { workingHoursText } from '../../lib/workingHours'
import { SLA_CALENDARS, targetFor, targetsInOtherDays } from './sla'

/** A worked example of the two clocks; on a form also what a later priority change does. */
export function SlaHoursTip({ onForm, tone }: { onForm?: boolean; tone?: 'default' | 'onDark' }) {
  const { t } = useTranslation()
  return (
    <InfoTip label={t('slaHours.tip.label')} tone={tone}>
      <p>{t('slaHours.tip.example')}</p>
      {onForm && <p>{t('slaHours.tip.priority')}</p>}
    </InfoTip>
  )
}

type SlaHoursFieldProps = {
  /** The project's targets for the priority on the form. */
  target: ProjectTarget
  type: TicketType
  /** The client's working hours. */
  hours: BusinessHours
  /** The other clock than the project's, if picked; null follows the project. */
  value: SlaCalendar | null
  onChange: (value: SlaCalendar | null) => void
  /** "cards" on the portal's report form, "dropdown" in the compact log dialog. */
  variant: 'cards' | 'dropdown'
}

/**
 * "Which hours count toward the SLA?" for a new ticket (owner, 29 Dec): working hours or 24 hours,
 * starting on the project's own clock for the priority. It can't be changed once the ticket exists,
 * so the rule is spelled out here.
 */
export function SlaHoursField({ target, type, hours, value, onChange, variant }: SlaHoursFieldProps) {
  const { t } = useTranslation()
  const selected = value ?? target.calendar
  const options = SLA_CALENDARS.map((k) => ({
    id: k,
    label: t(`slaHours.option.${k}`),
    rule: t(`slaHours.rule.${k}`, workingHoursText(t, hours)),
    isUsual: k === target.calendar,
  }))
  const pick = (k: SlaCalendar) => onChange(k === target.calendar ? null : k)
  const notes = [
    // The cards show both rules; a closed dropdown shows neither, so the chosen one goes below it.
    ...options.filter((o) => variant === 'dropdown' && o.id === selected).map((o) => o.rule),
    t('slaHours.fixed'),
    ...targetsInOtherDays(targetFor(target, type, value)).map((d) =>
      t(d.unit === 'wd' ? 'slaHours.otherDays.wd' : 'slaHours.otherDays.d', { target: formatTarget(t, d) }),
    ),
  ]
  const description = (
    <span className="flex flex-col gap-0.5">
      {[...new Set(notes)].map((note) => (
        <span key={note}>{note}</span>
      ))}
    </span>
  )
  return (
    <div className="relative">
      {variant === 'cards' ? (
        <OptionCardGroup label={t('slaHours.label')} description={description} value={selected} onChange={pick}>
          {options.map((o) => (
            <OptionCard key={o.id} value={o.id}>
              <span className="flex flex-wrap items-center gap-2">
                <span className="font-extrabold">{o.label}</span>
                {o.isUsual && <Pill tone="neutral">{t('slaHours.usual', { priority: target.priority })}</Pill>}
              </span>
              <span className="text-sm text-muted">{o.rule}</span>
            </OptionCard>
          ))}
        </OptionCardGroup>
      ) : (
        <Dropdown
          label={t('slaHours.label')}
          options={options.map((o) => ({
            id: o.id,
            label: o.isUsual ? t('slaHours.optionUsual', { option: o.label, priority: target.priority }) : o.label,
            description: o.rule,
          }))}
          value={selected}
          onChange={pick}
          description={description}
        />
      )}
      <span className="absolute top-0 right-0 inline-flex h-4 items-center">
        <SlaHoursTip onForm />
      </span>
    </div>
  )
}

/** Which hours a ticket's SLA counts, in words: "Working hours, Monday – Friday, 08:00 – 17:00 WIB". */
export function SlaHoursLine({ sla, tone }: { sla: TicketSla; tone?: 'default' | 'onDark' }) {
  const { t } = useTranslation()
  const text =
    sla.calendar === 'always' ? t('ticket.sla.always') : t('ticket.sla.business', workingHoursText(t, sla.businessHours))
  return (
    <span className="flex items-center gap-3">
      <span>{sla.calendarChosen ? t('ticket.sla.chosen', { hours: text }) : text}</span>
      <SlaHoursTip tone={tone} />
    </span>
  )
}
