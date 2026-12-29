import { Info } from 'lucide-react'
import type { ReactNode } from 'react'
import { Button as AriaButton, Dialog, DialogTrigger, Popover } from 'react-aria-components'

import { POPOVER_OFFSET_PX } from '../lib/constants'
import { cx } from '../lib/text'

type InfoTipProps = {
  /** Names the button and the panel, e.g. "How SLA hours are counted". */
  label: string
  /** On the navy cards. */
  tone?: 'default' | 'onDark'
  children: ReactNode
}

/**
 * An "i" button that explains a rule in more detail than fits beside it. It opens on press, not on
 * hover, so it works on a phone and by keyboard; Esc or a press outside closes it. Text someone
 * needs to make a choice stays visible next to the choice, never only in here.
 *
 * The button is a full 44px target; its negative margin keeps the line it sits on as tall as its
 * text. Don't put it inside a React Aria field: the field would take it for its own button.
 */
export function InfoTip({ label, tone = 'default', children }: InfoTipProps) {
  return (
    <DialogTrigger>
      <AriaButton
        aria-label={label}
        className={cx(
          '-m-3 inline-flex size-(--control-h-md) shrink-0 cursor-pointer items-center justify-center rounded-full',
          tone === 'onDark'
            ? 'text-on-dark-muted data-hovered:text-on-primary data-pressed:text-on-primary'
            : 'text-muted data-hovered:text-primary data-pressed:text-primary-hover',
        )}
      >
        <Info aria-hidden="true" className="size-(--icon-md)" />
      </AriaButton>
      <Popover
        offset={POPOVER_OFFSET_PX}
        className="w-(--info-tip-w) max-w-[calc(100vw-2*var(--space-4))] overflow-y-auto rounded-xl border border-border-strong bg-surface shadow-popover outline-none data-entering:animate-enter"
      >
        <Dialog aria-label={label} className="flex flex-col gap-2 p-4 text-sm text-ink-2 outline-none">
          {children}
        </Dialog>
      </Popover>
    </DialogTrigger>
  )
}
