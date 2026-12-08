import { useEffect, useRef, useState, type RefObject } from 'react'
import { useTranslation } from 'react-i18next'

import { uploadAttachment } from '../../api/attachments'
import type { AttachmentPolicy } from '../../api/client'
import { errorMessage } from '../../api/errors'
import type { UploadItem } from '../../components/AttachmentPicker'
import type { InlineImagesHandle } from '../../components/RichTextField'
import { checkFile, megabytesOf } from '../../lib/files'
import { attachmentSrc, dropPreview, isInlineImageFile, localSrc, namedPaste, setPreview } from '../../lib/inlineImages'

type Entry = UploadItem & { file: File; attachmentId?: string; inline: boolean }

/**
 * Files picked for one message, each uploaded as soon as it is picked. Files the policy rejects
 * never reach the network; uploads still running on unmount are cancelled.
 *
 * With `images` (the message field's handle), images dropped or pasted show in the text: the
 * local file at once, then the uploaded attachment. Removing the file takes the image out too.
 */
export function useAttachmentUploads(policy: AttachmentPolicy | undefined, images?: RefObject<InlineImagesHandle | null>) {
  const { t } = useTranslation()
  const [entries, setEntries] = useState<Entry[]>([])
  const controllers = useRef(new Map<number, AbortController>())
  const nextId = useRef(0)

  useEffect(() => {
    const running = controllers.current
    return () => running.forEach((c) => c.abort())
  }, [])

  const update = (localId: number, patch: Partial<Entry>) =>
    setEntries((list) => list.map((e) => (e.localId === localId ? { ...e, ...patch } : e)))

  const start = (localId: number, file: File, inline: boolean) => {
    const controller = new AbortController()
    controllers.current.set(localId, controller)
    uploadAttachment(file, controller.signal)
      .then((a) => {
        update(localId, { status: 'done', attachmentId: a.id, error: undefined })
        if (!inline) return
        const src = attachmentSrc(a.id)
        setPreview(src, URL.createObjectURL(file))
        dropPreview(localSrc(localId))
        // Still in the text: point it at the attachment. Taken out while failed: put it back.
        if (images?.current?.has(localSrc(localId))) images.current.replaceSrc(localSrc(localId), src)
        else images?.current?.insert(src, file.name)
      })
      .catch((e: unknown) => {
        if (controller.signal.aborted) return
        update(localId, { status: 'failed', error: errorMessage(t, e) })
        if (inline) images?.current?.remove(localSrc(localId))
      })
      .finally(() => controllers.current.delete(localId))
  }

  /** Adds files; with `asImages`, the images among them also show in the text. */
  const add = (picked: File[], { asImages = false } = {}) => {
    const max = policy?.maxPerMessage ?? Number.POSITIVE_INFINITY
    let kept = entries.filter((e) => e.status !== 'rejected').length
    const added: Entry[] = []
    for (const original of picked) {
      const file = namedPaste(original)
      const localId = ++nextId.current
      const inline = asImages && !!images && isInlineImageFile(file)
      const base = { localId, name: file.name, size: file.size, file, inline }
      const problem = policy ? checkFile(file, policy) : null
      if (problem) {
        const mb = policy ? megabytesOf(policy.maxBytes) : 0
        added.push({ ...base, inline: false, status: 'rejected', error: t(`attach.${problem}`, { max: mb }) })
      } else if (kept >= max) {
        added.push({ ...base, inline: false, status: 'rejected', error: t('attach.tooMany', { max }) })
      } else {
        kept++
        added.push({ ...base, status: 'uploading' })
        if (inline) {
          setPreview(localSrc(localId), URL.createObjectURL(file))
          images?.current?.insert(localSrc(localId), file.name)
        }
        start(localId, file, inline)
      }
    }
    setEntries((list) => [...list, ...added])
  }

  const remove = (localId: number) => {
    controllers.current.get(localId)?.abort()
    const entry = entries.find((e) => e.localId === localId)
    if (entry?.inline) {
      for (const src of [localSrc(localId), entry.attachmentId && attachmentSrc(entry.attachmentId)]) {
        if (!src) continue
        images?.current?.remove(src)
        dropPreview(src)
      }
    }
    setEntries((list) => list.filter((e) => e.localId !== localId))
  }

  const retry = (localId: number) => {
    const entry = entries.find((e) => e.localId === localId)
    if (!entry) return
    update(localId, { status: 'uploading', error: undefined })
    start(localId, entry.file, entry.inline)
  }

  /** After sending: the field is cleared by its owner. Sent images keep their previews. */
  const reset = () => {
    controllers.current.forEach((c) => c.abort())
    entries.forEach((e) => dropPreview(localSrc(e.localId)))
    setEntries([])
  }

  const attachmentIds = entries.flatMap((e) => (e.status === 'done' && e.attachmentId ? [e.attachmentId] : []))
  /** Uploading or failed files hold the form back until retried or removed. */
  const isBlocking = entries.some((e) => e.status === 'uploading' || e.status === 'failed')
  return { items: entries as UploadItem[], add, remove, retry, reset, attachmentIds, isBlocking }
}
