import type { ReactNode } from 'react'
import { DropZone, isFileDropItem, type DropItem } from 'react-aria-components'

import { cx } from '../lib/text'

type FileDropZoneProps = {
  /** Names the drop target for assistive tech, e.g. "Drop files to attach". */
  label: string
  /** Shown over the area while files are dragged over it. */
  dropHint: ReactNode
  onDropFiles: (files: File[]) => void
  isDisabled?: boolean
  className?: string
  children: ReactNode
}

/** The files among dropped items; text and links are left out. */
export async function filesOf(items: ReadonlyArray<DropItem>): Promise<File[]> {
  return Promise.all(items.filter(isFileDropItem).map((item) => item.getFile()))
}

/**
 * An area files can be dropped on. It adds drag and drop beside a form's file button, which
 * stays the keyboard way in; while files hover it, the area shows dropHint.
 */
export function FileDropZone({ label, dropHint, onDropFiles, isDisabled, className, children }: FileDropZoneProps) {
  return (
    <DropZone
      aria-label={label}
      isDisabled={isDisabled}
      // Dropped files are copied in, whatever the source offers to do with them.
      getDropOperation={() => 'copy'}
      onDrop={async (e) => {
        const files = await filesOf(e.items)
        if (files.length > 0) onDropFiles(files)
      }}
      className={cx('relative outline-none data-focus-visible:shadow-(--focus-ring)', className)}
    >
      {({ isDropTarget }) => (
        <>
          {children}
          {isDropTarget && (
            <div
              aria-hidden="true"
              className="pointer-events-none absolute inset-0 z-10 flex items-center justify-center rounded-[inherit] border-2 border-dashed border-primary bg-primary-tint/90 p-4 text-center text-sm font-bold text-primary"
            >
              {dropHint}
            </div>
          )}
        </>
      )}
    </DropZone>
  )
}
