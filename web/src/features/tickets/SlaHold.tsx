import { Pause, Play } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import type { Ticket } from '../../api/client'
import { Button } from '../../components/Button'
import { ConfirmDialog } from '../../components/Dialog'
import { ErrorAlert } from '../../components/ErrorAlert'
import { InfoTip } from '../../components/InfoTip'
import { MAX_REASON_LENGTH } from '../../lib/constants'
import { cx } from '../../lib/text'
import type { Audience } from './MessageThread'
import { useHoldSla, useResumeSla } from './queries'
import { shownPhase } from './slaFormat'
import { DONE_STATUSES } from './status'
import { useTimestamp } from './time'

/** What still keeps the resolution clock paused once the hold is over: the ticket's status. */
function stillPausedBy({ status, sla }: Ticket): 'reply' | 'test' | null {
  if (status === 'waiting_on_client' && sla.pauseOnWaitingClient) return 'reply'
  if (status === 'in_uat' && sla.pauseOnUat) return 'test'
  return null
}

/**
 * "Put SLA on hold" and "Resume SLA" (owner, 29 Dec), on the agent's navy SLA box and the
 * requester's service-level card. Both sides may do both; staff give a reason, which the client
 * sees. The rule is in the text beside each button, not only in the info button.
 */
export function SlaHold({ ticket, audience }: { ticket: Ticket; audience: Audience }) {
  const { t } = useTranslation()
  const { full, day } = useTimestamp()
  const put = useHoldSla(ticket.key)
  const resume = useResumeSla(ticket.key)
  const [confirming, setConfirming] = useState(false)
  if (DONE_STATUSES.includes(ticket.status)) return null

  const onDark = audience === 'agent'
  const { hold, firstResponseClock, resolutionClock } = ticket.sla
  // The portal never says a deadline was missed, so this line is for staff.
  const missed = onDark && [firstResponseClock, resolutionClock].some((c) => c && shownPhase(c) === 'breached')
  const pausedBy = stillPausedBy(ticket)
  const deadline = ticket.uat?.autoApproveAt
  const muted = onDark ? 'text-on-dark-muted' : 'text-muted'
  const buttonVariant = onDark ? 'outlineOnDark' : 'outline'

  return (
    <div className={cx('flex flex-col gap-2.5 border-t pt-3 text-sm', onDark ? 'border-ink-2' : 'border-border-subtle')}>
      {hold ? (
        <>
          <p className="font-bold">
            {t(hold.by ? 'ticket.sla.hold.since' : 'ticket.sla.hold.sinceUnknown', { when: full(hold.since), name: hold.by })}
          </p>
          {hold.reason && <p>{t('ticket.sla.hold.reason', { reason: hold.reason })}</p>}
          <p className={cx('text-xs', muted)}>{t('ticket.sla.hold.stopped')}</p>
          {missed && <p className={cx('text-xs', muted)}>{t('ticket.sla.hold.missed')}</p>}
        </>
      ) : (
        resume.isSuccess && (
          <p role="status">
            {pausedBy ? t(`ticket.sla.hold.resumedPaused.${audience}.${pausedBy}`) : t('ticket.sla.hold.resumed')}
          </p>
        )
      )}
      <div className="flex items-center gap-4">
        {hold ? (
          <Button
            variant={buttonVariant}
            size="sm"
            icon={<Play aria-hidden="true" className="size-(--icon-sm)" />}
            isPending={resume.isPending}
            onPress={() => resume.mutate()}
          >
            {t('ticket.sla.hold.resume')}
          </Button>
        ) : (
          <Button
            variant={buttonVariant}
            size="sm"
            icon={<Pause aria-hidden="true" className="size-(--icon-sm)" />}
            onPress={() => {
              resume.reset()
              setConfirming(true)
            }}
          >
            {t('ticket.sla.hold.put')}
          </Button>
        )}
        <InfoTip label={t('ticket.sla.hold.tipLabel')} tone={onDark ? 'onDark' : 'default'}>
          <p>{t('ticket.sla.hold.tip')}</p>
        </InfoTip>
      </div>
      <ErrorAlert error={resume.error} />
      {confirming && (
        <ConfirmDialog
          isOpen
          onOpenChange={(open) => {
            if (!open) {
              setConfirming(false)
              put.reset()
            }
          }}
          title={t('ticket.sla.hold.dialog.title')}
          confirmLabel={t('ticket.sla.hold.dialog.confirm')}
          reasonLabel={onDark ? t('ticket.sla.hold.dialog.reason') : undefined}
          reasonMaxLength={MAX_REASON_LENGTH}
          isPending={put.isPending}
          error={<ErrorAlert error={put.error} />}
          onConfirm={(reason) => put.mutate(onDark ? { reason } : {}, { onSuccess: () => setConfirming(false) })}
        >
          <span className="flex flex-col gap-2">
            <span>{t('ticket.sla.hold.dialog.body')}</span>
            {deadline && <span>{t('ticket.sla.hold.dialog.deadline', { date: day(deadline) })}</span>}
          </span>
        </ConfirmDialog>
      )}
    </div>
  )
}
