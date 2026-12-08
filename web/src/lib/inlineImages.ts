import { fileExtension } from './files'

/**
 * An inline image is one of a description's or message's attachments, shown in its text as
 * `![name](attachment:<id>)` (API: richtext.AttachmentScheme).
 */
export const ATTACHMENT_SCHEME = 'attachment:'
/** Marks an image still uploading in the editor: `attachment:local-3`. Never sent: uploads block sending. */
const LOCAL_PREFIX = 'local-'

/** Files the API stores as images (tickets.IsInlineImage), by extension. */
const INLINE_IMAGE_EXTENSIONS = ['.png', '.jpg', '.jpeg', '.gif', '.webp']

export function isInlineImageFile(file: File): boolean {
  return INLINE_IMAGE_EXTENSIONS.includes(fileExtension(file.name))
}

export const attachmentSrc = (id: string) => `${ATTACHMENT_SCHEME}${id}`
export const localSrc = (localId: number) => `${ATTACHMENT_SCHEME}${LOCAL_PREFIX}${localId}`

export function isAttachmentSrc(src: string | null | undefined): src is string {
  return !!src && src.startsWith(ATTACHMENT_SCHEME)
}

export function isLocalSrc(src: string): boolean {
  return src.startsWith(`${ATTACHMENT_SCHEME}${LOCAL_PREFIX}`)
}

/** The attachment id an image points at (the API checks it), or null for anything else. */
export function attachmentIdOf(src: string | null | undefined): string | null {
  if (!isAttachmentSrc(src) || isLocalSrc(src)) return null
  return src.slice(ATTACHMENT_SCHEME.length) || null
}

/**
 * Pictures of files picked in this tab, by image src. A pending upload can't be downloaded yet,
 * so the editor shows the local file; the sent message then shows it without a download.
 */
const previews = new Map<string, string>()

export function setPreview(src: string, url: string) {
  previews.set(src, url)
}

export function previewOf(src: string): string | undefined {
  return previews.get(src)
}

export function dropPreview(src: string) {
  const url = previews.get(src)
  previews.delete(src)
  if (url && ![...previews.values()].includes(url)) URL.revokeObjectURL(url)
}

/** A pasted screenshot arrives as "image.png": give it a name that tells several apart. */
const PASTED_NAME = 'pasted-image'
/** Digits in each part of the pasted file's time stamp (pasted-image-20261208-142305.png). */
const STAMP_DIGITS = 2
const PASTED_DEFAULT_NAMES = ['image.png', 'image.jpeg', 'image.jpg', 'image.gif', 'image.webp']

export function namedPaste(file: File, now = new Date()): File {
  if (!PASTED_DEFAULT_NAMES.includes(file.name.toLowerCase())) return file
  const two = (n: number) => String(n).padStart(STAMP_DIGITS, '0')
  const date = `${now.getFullYear()}${two(now.getMonth() + 1)}${two(now.getDate())}`
  const stamp = `${date}-${two(now.getHours())}${two(now.getMinutes())}${two(now.getSeconds())}`
  return new File([file], `${PASTED_NAME}-${stamp}${fileExtension(file.name)}`, { type: file.type })
}
