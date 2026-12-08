import { ImageOff } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { useAttachmentImage } from '../api/attachmentImages'
import { attachmentIdOf, isLocalSrc, previewOf } from '../lib/inlineImages'
import { cx } from '../lib/text'
import { Spinner } from './Spinner'

type InlineImageProps = {
  /** `attachment:<id>`, or `attachment:local-<n>` while the file uploads. */
  src: string
  alt: string
  /** In a sent message the picture opens full size; in the editor a click selects it. */
  opensFullSize?: boolean
  /** The editor's selected image. */
  isSelected?: boolean
}

const picture = 'block max-h-96 max-w-full rounded-md border border-border-subtle'

/** A screenshot shown in the text of a description or message. */
export function InlineImage({ src, alt, opensFullSize, isSelected }: InlineImageProps) {
  const { t } = useTranslation()
  const id = attachmentIdOf(src)
  const uploading = isLocalSrc(src)
  const remote = useAttachmentImage(id ?? '', src, id !== null)
  const url = uploading ? previewOf(src) : remote.url

  if (!uploading && remote.isLoading) {
    return (
      <span
        role="img"
        data-inline-image=""
        aria-label={t('attach.imageLoading', { name: alt })}
        className="my-1.5 block h-40 w-full max-w-md animate-pulse rounded-md bg-tint"
      />
    )
  }
  if (!url) {
    return (
      <span data-inline-image="" className="my-1.5 flex w-fit items-center gap-1.5 rounded-md bg-tint px-2.5 py-1 text-sm text-muted">
        <ImageOff aria-hidden="true" className="size-(--icon-sm) shrink-0" />
        {t('attach.imageUnavailable', { name: alt })}
      </span>
    )
  }
  const img = (
    <img
      src={url}
      alt={alt}
      loading="lazy"
      className={cx(picture, uploading && 'opacity-60', isSelected && 'shadow-(--focus-ring)')}
    />
  )
  if (uploading) {
    return (
      <span className="relative block w-fit max-w-full">
        {img}
        <span className="absolute inset-0 flex items-center justify-center">
          <Spinner className="text-primary" />
          <span className="sr-only">{t('attach.uploading')}</span>
        </span>
      </span>
    )
  }
  // In the editor the node view's wrapper carries data-inline-image.
  if (!opensFullSize) return img
  return (
    <a
      data-inline-image=""
      href={url}
      target="_blank"
      rel="noopener"
      aria-label={t('attach.openImage', { name: alt })}
      className="my-1.5 block w-fit max-w-full rounded-md focus-visible:shadow-(--focus-ring) focus-visible:outline-none"
    >
      {img}
    </a>
  )
}
