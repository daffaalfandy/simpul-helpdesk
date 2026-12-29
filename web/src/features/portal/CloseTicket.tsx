import { CircleX } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import type { Ticket } from '../../api/client'
import { Button } from '../../components/Button'
import { ConfirmDialog } from '../../components/Dialog'
import { ErrorAlert } from '../../components/ErrorAlert'
import { InfoTip } from '../../components/InfoTip'
import { useCloseTicket } from './queries'

/**
 * "Close ticket" (owner, 29 Dec): the client ends a ticket at any step. It can't be undone, so the
 * button only opens a confirmation; the info button says when to close and how Closed differs from
 * Done.
 */
export function CloseTicket({ ticket, onClosed }: { ticket: Ticket; onClosed: () => void }) {
  const { t } = useTranslation()
  const [confirming, setConfirming] = useState(false)
  const close = useCloseTicket(ticket.key, () => {
    setConfirming(false)
    onClosed()
  })
  return (
    <div className="flex items-center gap-4">
      <Button
        variant="outline"
        icon={<CircleX aria-hidden="true" className="size-(--icon-md)" />}
        onPress={() => setConfirming(true)}
      >
        {t('portal.close.button')}
      </Button>
      <InfoTip label={t('portal.close.tipLabel')}>
        <p>{t('portal.close.tip')}</p>
      </InfoTip>
      {confirming && (
        <ConfirmDialog
          isOpen
          tone="danger"
          onOpenChange={(open) => {
            if (!open) {
              setConfirming(false)
              close.reset()
            }
          }}
          title={t('portal.close.dialog.title', { key: ticket.key })}
          confirmLabel={t('portal.close.dialog.confirm')}
          isPending={close.isPending}
          error={<ErrorAlert error={close.error} />}
          onConfirm={() => close.mutate(undefined)}
        >
          <div className="flex flex-col gap-2">
            <p>{t('portal.close.dialog.body', { title: ticket.subject })}</p>
            {ticket.uat?.canAnswer && <p>{t('portal.close.dialog.duringTest')}</p>}
          </div>
        </ConfirmDialog>
      )}
    </div>
  )
}
