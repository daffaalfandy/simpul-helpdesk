import { queryOptions, useQuery } from '@tanstack/react-query'

import { previewOf } from '../lib/inlineImages'
import { api } from './client'
import { queryKeys } from './queries'
import { unwrap } from './unwrap'

/**
 * An inline image as an object URL. It is fetched with the API client because an `<img src>`
 * can't send the organization header; files picked in this tab show from memory instead.
 */
const attachmentImageQueryOptions = (id: string) =>
  queryOptions({
    queryKey: queryKeys.attachmentImage(id),
    queryFn: async () => {
      const blob = await unwrap(
        api.GET('/attachments/{attachmentId}', { params: { path: { attachmentId: id } }, parseAs: 'blob' }),
      )
      return URL.createObjectURL(blob as Blob)
    },
    // A file never changes after upload.
    staleTime: Number.POSITIVE_INFINITY,
  })

export function useAttachmentImage(id: string, src: string, enabled: boolean) {
  const local = previewOf(src)
  const query = useQuery({ ...attachmentImageQueryOptions(id), enabled: enabled && !local })
  return { url: local ?? query.data, isLoading: enabled && !local && query.isPending }
}
