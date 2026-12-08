import { useSuspenseQuery } from '@tanstack/react-query'
import { useRef, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'

import type { MessageVisibility, Ticket } from '../../api/client'
import { attachmentPolicyQueryOptions } from '../../api/queries'
import { AttachmentPicker } from '../../components/AttachmentPicker'
import { Button } from '../../components/Button'
import { ErrorAlert } from '../../components/ErrorAlert'
import { FileDropZone } from '../../components/FileDropZone'
import { SegmentedTabs } from '../../components/SegmentedTabs'
import { RichTextField, type InlineImagesHandle } from '../../components/RichTextField'
import { MAX_MESSAGE_LENGTH } from '../../lib/constants'
import { megabytesOf } from '../../lib/files'
import { runeLength } from '../../lib/text'
import { useAddMessage } from './queries'
import { useAttachmentUploads } from './useAttachmentUploads'

/** "Reply to client" vs "Internal note" (HANDOFF §4); the note tab turns the field yellow. */
export function AgentComposer({ ticket }: { ticket: Ticket }) {
  const { t } = useTranslation()
  const { data: policy } = useSuspenseQuery(attachmentPolicyQueryOptions)
  const images = useRef<InlineImagesHandle>(null)
  const uploads = useAttachmentUploads(policy, images)
  const addFiles = (files: File[]) => uploads.add(files, { asImages: true })
  const send = useAddMessage(ticket.key)
  const [mode, setMode] = useState<MessageVisibility>('public')
  const [body, setBody] = useState('')
  const [submitted, setSubmitted] = useState(false)
  const empty = body.trim() === ''
  const tooLong = runeLength(body) > MAX_MESSAGE_LENGTH
  const locked = ticket.status === 'closed'

  const submit = (e: FormEvent) => {
    e.preventDefault()
    setSubmitted(true)
    if (empty || tooLong || uploads.isBlocking) return
    send.mutate(
      { visibility: mode, body: body.trim(), attachmentIds: uploads.attachmentIds },
      {
        onSuccess: () => {
          setBody('')
          setSubmitted(false)
          uploads.reset()
        },
      },
    )
  }

  return (
    <section aria-label={t('ticket.composer.tabs')} className="overflow-hidden rounded-xl border border-border-strong bg-surface">
      <FileDropZone label={t('attach.dropLabel')} dropHint={t('attach.dropHint')} onDropFiles={addFiles} isDisabled={locked}>
        <form onSubmit={submit} className="flex flex-col gap-3 pb-4">
          <SegmentedTabs
            variant="flush"
            label={t('ticket.composer.tabs')}
            tabs={[
              { id: 'public', label: t('ticket.composer.reply') },
              { id: 'internal', label: t('ticket.composer.note') },
            ]}
            selectedKey={mode}
            onSelectionChange={setMode}
          >
            {(tab) => (
              <RichTextField
                label={
                  tab === 'internal'
                    ? t('ticket.composer.noteLabel')
                    : t('ticket.composer.replyLabel', { name: ticket.requester.name })
                }
                placeholder={tab === 'internal' ? t('ticket.composer.notePlaceholder') : t('ticket.composer.replyPlaceholder')}
                tone={tab === 'internal' ? 'internal' : 'default'}
                value={body}
                onChange={setBody}
                maxLength={MAX_MESSAGE_LENGTH}
                isDisabled={locked}
                isInvalid={submitted && empty}
                errorMessage={t('ticket.composer.bodyRequired')}
                onFiles={addFiles}
                imagesRef={images}
              />
            )}
          </SegmentedTabs>
          <div className="flex flex-col gap-3 px-4">
            <div className="flex flex-wrap items-start justify-between gap-3">
              <AttachmentPicker
                items={uploads.items}
                onSelect={(files) => uploads.add(files)}
                onRemove={uploads.remove}
                onRetry={uploads.retry}
                accept={policy.extensions}
                buttonLabel={t('attach.button')}
                hint={t('attach.hint', { max: megabytesOf(policy.maxBytes) })}
                isDisabled={locked}
              />
              <Button type="submit" variant="dark" isPending={send.isPending} isDisabled={locked}>
                {mode === 'internal' ? t('ticket.composer.saveNote') : t('ticket.composer.sendReply')}
              </Button>
            </div>
            {submitted && uploads.isBlocking && <p className="text-xs font-semibold text-danger">{t('attach.waitForUploads')}</p>}
            <ErrorAlert error={send.error} />
          </div>
        </form>
      </FileDropZone>
    </section>
  )
}
